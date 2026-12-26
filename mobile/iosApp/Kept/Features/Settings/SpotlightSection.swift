import SwiftUI

/// "Find payments in Spotlight": off until the user switches it on.
struct SpotlightSection: View {
    var body: some View {
        let index = SpotlightIndex.shared
        Section {
            Toggle("Find payments in Spotlight", isOn: enabled)
            if index.indexing {
                if let progress = index.progress {
                    ProgressView(value: progress)
                } else {
                    ProgressView()
                }
            }
            if let problem = index.problem {
                Text(problem)
                    .font(.footnote)
                    .foregroundStyle(KeptColor.warning)
            }
        } header: {
            Text("Search")
        } footer: {
            Text("The names of shops, creditors and bills are stored in this iPhone's search index, amounts are not. It stays on the device.")
        }
    }

    private var enabled: Binding<Bool> {
        Binding(
            get: { SpotlightIndex.shared.enabled },
            set: { on in
                if on {
                    SpotlightIndex.shared.switchOn()
                } else {
                    SpotlightIndex.shared.reset()
                }
            }
        )
    }
}
