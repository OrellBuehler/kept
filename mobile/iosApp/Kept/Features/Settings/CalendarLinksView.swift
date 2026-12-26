import SwiftUI
import UIKit

/// Calendar addresses that show when bills are due.
struct CalendarLinksView: View {
    @State private var store = PageStore<CalendarLinksPage>(path: "settings/calendar")
    @State private var editing: CalendarLinksPage.Item?
    @State private var address: CalendarLinksAddress?
    @State private var name = ""
    @State private var showAmounts = false
    @State private var suggested = false
    @Environment(\.formats) private var formats

    var body: some View {
        PageView("Calendar", store: store) { page in
            content(page)
        }
        .task {
            if !suggested {
                suggested = true
                name = suggestedName
            }
        }
        .sheet(item: $editing) { link in
            CalendarLinksEditSheet(store: store, link: link)
        }
        .sheet(item: $address) { created in
            CalendarLinksAddressSheet(address: created)
        }
    }

    private var suggestedName: String {
        UIDevice.current.userInterfaceIdiom == .pad ? "iPad" : "iPhone"
    }

    private func content(_ page: CalendarLinksPage) -> some View {
        List {
            Section {
                Text("See when bills are due in the calendar of your phone or computer.")
                    .foregroundStyle(.secondary)
            }
            if !page.links.isEmpty {
                linksSection(page)
            }
            if page.links.count >= page.max {
                Section {
                    Text(CalendarLinksLogic.fullText(page.max)).foregroundStyle(.secondary)
                }
            } else {
                newSection
            }
        }
    }

    private func linksSection(_ page: CalendarLinksPage) -> some View {
        Section("Links") {
            ForEach(page.links) { link in
                Button {
                    store.formErrors = [:]
                    editing = link
                } label: {
                    linkRow(link)
                }
                .buttonStyle(.plain)
                .accessibilityHint("Edits the link")
            }
        }
    }

    private func linkRow(_ link: CalendarLinksPage.Item) -> some View {
        let used: String = link.lastUsedAt.map { "Used " + ImportText.dateTime($0, locale: formats.locale) }
            ?? "Not used yet"
        return VStack(alignment: .leading, spacing: 4) {
            Text(link.name)
            if link.showAmounts {
                Pill("Shows amounts")
            }
            Text(used).font(.caption).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
    }

    private var newSection: some View {
        Section("New link") {
            TextField("Name", text: $name)
                .autocorrectionDisabled()
            FieldError(store.formErrors["name"])
            CalendarLinksAmountsToggle(isOn: $showAmounts)
            FieldError(store.formErrors["form"])
            Button {
                Task { await create() }
            } label: {
                if store.busy {
                    ProgressView().accessibilityLabel("Creating")
                } else {
                    Text("Create link")
                }
            }
            .disabled(store.busy || name.trimmingCharacters(in: .whitespaces).isEmpty)
        }
    }

    private func create() async {
        let form = CalendarLinksLogic.form(id: nil, name: name, showAmounts: showAmounts)
        guard let result = await store.submit("create", form: form) else { return }
        name = suggestedName
        showAmounts = false
        do {
            let created = try result.decode(CalendarLinksCreated.self)
            address = CalendarLinksAddress(url: created.url, localOnly: created.localOnly ?? false)
        } catch {
            store.message = "The link was created, but its address could not be read. Remove it and create another."
        }
    }
}

private struct CalendarLinksAmountsToggle: View {
    @Binding var isOn: Bool

    var body: some View {
        Toggle(isOn: $isOn) {
            Text("Show amounts")
            Text("Calendar services such as Google or iCloud can then read them.")
        }
    }
}

/// Renames a link or removes it. The address stays the same.
private struct CalendarLinksEditSheet: View {
    let store: PageStore<CalendarLinksPage>
    let link: CalendarLinksPage.Item

    @State private var name: String
    @State private var showAmounts: Bool
    @State private var confirmRemove = false
    @Environment(\.dismiss) private var dismiss

    init(store: PageStore<CalendarLinksPage>, link: CalendarLinksPage.Item) {
        self.store = store
        self.link = link
        _name = State(initialValue: link.name)
        _showAmounts = State(initialValue: link.showAmounts)
    }

    private var messageBinding: Binding<String?> {
        Binding(
            get: { store.message },
            set: { store.message = $0 }
        )
    }

    var body: some View {
        FormSheet(
            "Edit link",
            busy: store.busy,
            error: store.formErrors["form"],
            submitLabel: "Save changes",
            onSubmit: { await save() },
            content: {
                fields
                removeSection
            }
        )
        .messageAlert(messageBinding)
    }

    private var fields: some View {
        Section {
            TextField("Name", text: $name)
                .autocorrectionDisabled()
            FieldError(store.formErrors["name"])
            CalendarLinksAmountsToggle(isOn: $showAmounts)
        } footer: {
            Text("The address stays the same.")
        }
    }

    private var removeSection: some View {
        Section {
            Button("Remove", role: .destructive) { confirmRemove = true }
                .disabled(store.busy)
                .confirmationDialog("Remove \(link.name)?", isPresented: $confirmRemove, titleVisibility: .visible) {
                    Button("Remove", role: .destructive) { Task { await remove() } }
                } message: {
                    Text("Calendars that use this link stop updating.")
                }
        }
    }

    private func save() async -> Bool {
        let form = CalendarLinksLogic.form(id: link.id, name: name, showAmounts: showAmounts)
        let result = await store.submit("update", form: form)
        return result != nil
    }

    private func remove() async {
        var form = FormFields()
        form.set("id", link.id)
        let result = await store.submit("remove", form: form)
        if result != nil { dismiss() }
    }
}
