import SwiftUI
import UniformTypeIdentifiers

struct ImportPickedFile: Sendable {
    /// Tells one choice from the next, so that each file is sent once by itself.
    let id = UUID()
    let name: String
    let data: Data
}

/// Upload a statement: choose the file, then review it.
struct ImportView: View {
    @State private var store = PageStore<ImportPage>(path: "import")
    @State private var chosenAccount = ""
    @State private var picked: ImportPickedFile?
    @State private var sentFile: UUID?
    @State private var picking = false
    @State private var fileError: String?
    @State private var showAllRecent = false
    @State private var showWatchFolder = false
    @State private var fromShare: SharedStatement?
    private let shared: UUID?

    @Environment(Router.self) private var router
    @Environment(\.formats) private var formats
    @Environment(AppModel.self) private var model

    init(shared: UUID? = nil) {
        self.shared = shared
    }

    private static let recentShown = 5

    var body: some View {
        PageView("Import", store: store) { page in
            list(page)
        }
        .fileImporter(isPresented: $picking, allowedContentTypes: Self.contentTypes()) { result in
            pick(result)
        }
        .onAppear { takeShared() }
    }

    private func takeShared() {
        guard let shared, let statement = model.takeSharedStatement(shared) else { return }
        fromShare = statement
        picked = statement.file
    }

    private func dropShared() {
        if let fromShare { _ = model.takeSharedStatement(fromShare.id) }
        fromShare = nil
    }

    private func list(_ page: ImportPage) -> some View {
        List {
            if page.accounts.isEmpty {
                noAccounts()
            } else {
                uploadSection(page)
            }
            waitingSection(page.inbox.entries.filter { $0.status == "review" })
            recentSection(page)
            if page.inbox.enabled {
                watchFolderSection(page.inbox)
            }
        }
        .onChange(of: picked?.id, initial: true) {
            sendNewFile(page)
        }
    }

    private static func contentTypes() -> [UTType] {
        var types: [UTType] = [.xml, .commaSeparatedText, .plainText]
        for ext in ["xlsx", "sta", "mt940", "940"] {
            if let type = UTType(filenameExtension: ext) { types.append(type) }
        }
        return types
    }

    @ViewBuilder
    private func noAccounts() -> some View {
        Section {
            ContentUnavailableView {
                Label("Add an account first", systemImage: "building.columns")
            } description: {
                Text("A file is always imported into one of your accounts.")
            } actions: {
                Button("Go to accounts") { router.tab = .accounts }
            }
        }
    }

    // MARK: Upload

    @ViewBuilder
    private func uploadSection(_ page: ImportPage) -> some View {
        Section {
            if let picked {
                pickedRow(picked)
            }
            FieldError(fileError ?? store.formErrors["file"])
            FieldError(store.formErrors["form"])
            if let error = store.formErrors["accountId"] {
                accountChoice(page, error: error)
            }
            if let picked {
                continueRow(page, file: picked)
            }
            chooseButton()
        } footer: {
            Text("CAMT (.xml), MT940, CSV or Excel, up to 20 MB. You check everything before it is saved.")
        }
    }

    private func pickedRow(_ file: ImportPickedFile) -> some View {
        HStack {
            Image(systemName: "doc.text")
            VStack(alignment: .leading, spacing: 2) {
                Text(file.name).lineLimit(2)
                Text(ImportText.bytes(file.data.count)).font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private func accountChoice(_ page: ImportPage, error: String) -> some View {
        Picker("Into account", selection: accountBinding(page)) {
            Text("Choose an account").tag("")
            ForEach(page.accounts) { account in
                Text(accountLabel(account)).tag(account.id)
            }
        }
        FieldError(error)
    }

    @ViewBuilder
    private func continueRow(_ page: ImportPage, file: ImportPickedFile) -> some View {
        if store.busy {
            HStack(spacing: 12) {
                ProgressView()
                Text("Reading \(file.name)…")
            }
        } else {
            Button("Continue") {
                Task { await upload(file, account: ImportText.uploadAccount(page, chosen: chosenAccount)) }
            }
            .disabled(store.formErrors["accountId"] != nil && ImportText.uploadAccount(page, chosen: chosenAccount).isEmpty)
        }
    }

    private func chooseButton() -> some View {
        Button {
            picking = true
        } label: {
            Label(picked == nil ? "Choose file" : "Choose another file", systemImage: "folder")
        }
        .disabled(store.busy)
    }

    private func accountBinding(_ page: ImportPage) -> Binding<String> {
        Binding(
            get: { ImportText.uploadAccount(page, chosen: chosenAccount) },
            set: { chosenAccount = $0 }
        )
    }

    private func accountLabel(_ account: ImportPage.Account) -> String {
        var label = "\(account.name) (\(account.currency))"
        if let institution = account.institutionName, !institution.isEmpty {
            label += " · \(institution)"
        }
        return label
    }

    private func pick(_ result: Result<URL, Error>) {
        fileError = nil
        store.formErrors = [:]
        dropShared()
        switch result {
        case let .failure(error):
            fileError = error.localizedDescription
        case let .success(url):
            let scoped = url.startAccessingSecurityScopedResource()
            defer {
                if scoped { url.stopAccessingSecurityScopedResource() }
            }
            do {
                let data = try Data(contentsOf: url)
                if data.count > ImportText.maxUploadBytes {
                    fileError = "This file is \(ImportText.bytes(data.count)); the limit is 20 MB."
                    picked = nil
                } else if data.isEmpty {
                    fileError = "The file is empty."
                    picked = nil
                } else {
                    picked = ImportPickedFile(name: url.lastPathComponent, data: data)
                }
            } catch {
                fileError = "The file could not be read."
                picked = nil
            }
        }
    }

    /// Sends a file as soon as it is chosen.
    private func sendNewFile(_ page: ImportPage) {
        guard let file = picked, file.id != sentFile, !page.accounts.isEmpty else { return }
        sentFile = file.id
        chosenAccount = ""
        Task { await upload(file, account: ImportText.uploadAccount(page, chosen: "")) }
    }

    private func upload(_ file: ImportPickedFile, account: String) async {
        var form = FormFields()
        if !account.isEmpty { form.set("accountId", account) }
        form.file(
            "file",
            name: file.name,
            contentType: ImportText.contentType(forFileName: file.name),
            data: file.data
        )
        let result = await store.submit("upload", form: form, reload: false)
        guard let fromShare else { return }
        if result == nil {
            // Waits again, so that signing in again after a lost session does not lose it.
            model.keepSharedStatement(fromShare)
        } else {
            dropShared()
        }
    }

    // MARK: Waiting

    @ViewBuilder
    private func waitingSection(_ entries: [ImportPage.InboxEntry]) -> some View {
        if !entries.isEmpty {
            Section("Waiting for you") {
                ForEach(entries) { entry in
                    waitingRow(entry)
                }
            }
        }
    }

    private func waitingRow(_ entry: ImportPage.InboxEntry) -> some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 4) {
                Text(entry.fileName).lineLimit(2)
                Text(waitingDetail(entry)).font(.caption).foregroundStyle(.secondary)
            }
            Spacer(minLength: 8)
            Button("Review") {
                Task {
                    await store.submit(
                        "reviewInbox",
                        form: FormFields(["entryId": entry.id]),
                        showRefusal: true,
                        reload: false
                    )
                }
            }
            .buttonStyle(.bordered)
            .disabled(store.busy)
        }
    }

    private func waitingDetail(_ entry: ImportPage.InboxEntry) -> String {
        var parts: [String] = []
        if let account = entry.accountName { parts.append(account) }
        if let reason = entry.reason { parts.append(reason) }
        parts.append(ImportText.dateTime(entry.updatedAt, locale: formats.locale))
        return parts.joined(separator: " · ")
    }

    // MARK: Recent

    @ViewBuilder
    private func recentSection(_ page: ImportPage) -> some View {
        let recent: [ImportPage.Recent] = page.recentImports
        if !recent.isEmpty {
            Section("Recent imports") {
                ForEach(showAllRecent ? recent : Array(recent.prefix(Self.recentShown))) { item in
                    NavigationLink(value: Route.accountImports(item.accountId)) {
                        recentRow(item)
                    }
                }
                if !showAllRecent, recent.count > Self.recentShown {
                    Button("Show \(recent.count - Self.recentShown) more") { showAllRecent = true }
                }
            }
        } else if !page.accounts.isEmpty {
            Section {
                Text("No imports yet.").foregroundStyle(.secondary)
            }
        }
    }

    private func recentRow(_ item: ImportPage.Recent) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(item.fileName).lineLimit(1)
            Text("\(item.accountName) · \(ImportText.counts(new: item.newCount, duplicate: item.duplicateCount))")
                .font(.caption)
                .foregroundStyle(.secondary)
            if !item.warnings.isEmpty {
                Text(ImportText.plural(item.warnings.count, "warning"))
                    .font(.caption)
                    .foregroundStyle(KeptColor.warning)
            }
            Text(ImportText.dateTime(item.createdAt, locale: formats.locale))
                .font(.caption2)
                .foregroundStyle(.tertiary)
        }
    }

    // MARK: Watch folder

    private func watchFolderSection(_ inbox: ImportPage.Inbox) -> some View {
        let handled: [ImportPage.InboxEntry] = inbox.entries.filter { $0.status != "review" }
        let failed: Int = handled.filter { $0.status == "failed" }.count
        return Section {
            DisclosureGroup(isExpanded: $showWatchFolder) {
                Text(watchFolderText(inbox)).font(.caption).foregroundStyle(.secondary)
                ForEach(handled) { entry in
                    handledRow(entry)
                }
            } label: {
                HStack {
                    Text("Watch folder")
                    Spacer(minLength: 8)
                    if failed > 0 {
                        Pill("\(failed) failed", color: KeptColor.negative)
                    }
                }
            }
        }
    }

    private func watchFolderText(_ inbox: ImportPage.Inbox) -> String {
        let intro = "Files you put into your inbox folder are imported by themselves when they match an account and nothing needs checking."
        if let scan = inbox.lastScan {
            let checked: String = ImportText.dateTime(scan.at, locale: formats.locale)
            return "\(intro) Last checked: \(checked)."
        }
        return "\(intro) Not checked yet."
    }

    private func handledDetail(_ entry: ImportPage.InboxEntry) -> String {
        var parts: [String] = []
        if entry.status == "imported" {
            if let account = entry.accountName { parts.append(account) }
            parts.append(ImportText.counts(new: entry.newCount ?? 0, duplicate: entry.duplicateCount ?? 0))
        } else {
            parts.append(entry.status == "failed" ? "Failed" : "Already imported")
            if let account = entry.accountName { parts.append(account) }
            if let reason = entry.reason { parts.append(reason) }
        }
        return parts.joined(separator: " · ")
    }

    private func handledRow(_ entry: ImportPage.InboxEntry) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(entry.fileName).lineLimit(1)
            Text(handledDetail(entry))
                .font(.caption)
                .foregroundStyle(entry.status == "failed" ? KeptColor.negative : Color.secondary)
            Text(ImportText.dateTime(entry.updatedAt, locale: formats.locale))
                .font(.caption2)
                .foregroundStyle(.tertiary)
        }
    }
}
