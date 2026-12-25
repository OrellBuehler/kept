import UIKit
import Vision

/// One recognised piece of text. `box` is Vision's: 0 to 1, from the bottom left.
struct BillTextLine: Sendable, Equatable {
    let text: String
    let box: CGRect
}

/// The text of a photographed page, put under its image so the server can read the PDF.
enum BillTextLayer {
    /// Empty when the recognition fails: the PDF then has no text, as before.
    nonisolated static func lines(in image: UIImage) async -> [BillTextLine] {
        guard let cgImage = image.cgImage else { return [] }
        var request = RecognizeTextRequest()
        request.recognitionLevel = .accurate
        request.usesLanguageCorrection = true
        request.recognitionLanguages = ["de-DE", "fr-FR", "it-IT", "en-US"].map { Locale.Language(identifier: $0) }
        do {
            let observations = try await request.perform(on: cgImage)
            return observations.compactMap { observation -> BillTextLine? in
                guard let candidate = observation.topCandidates(1).first else { return nil }
                return BillTextLine(text: candidate.string, box: observation.boundingBox.cgRect)
            }
        } catch {
            return []
        }
    }

    /// The lines as visual rows, top to bottom, each left to right: a label and its amount end up in one row.
    nonisolated static func rows(_ lines: [BillTextLine]) -> [[BillTextLine]] {
        var rows: [[BillTextLine]] = []
        for line in lines.sorted(by: { $0.box.midY > $1.box.midY }) {
            if let first = rows.last?.first,
               abs(first.box.midY - line.box.midY) < min(first.box.height, line.box.height) / 2 {
                rows[rows.count - 1].append(line)
            } else {
                rows.append([line])
            }
        }
        return rows.map { row in row.sorted { $0.box.minX < $1.box.minX } }
    }

    nonisolated static func text(_ rows: [[BillTextLine]]) -> String {
        rows.map { row in row.map(\.text).joined(separator: " ") }.joined(separator: "\n")
    }

    /// Draws into the current PDF page. A row shares one size and baseline, so a PDF reader sees it as one line;
    /// each piece is stretched to the width it has on the page.
    nonisolated static func draw(_ rows: [[BillTextLine]], page: CGSize, in context: CGContext) {
        for row in rows {
            let count = CGFloat(row.count)
            let height = row.reduce(0) { $0 + $1.box.height } / count * page.height
            guard height >= 1 else { continue }
            let midY = row.reduce(0) { $0 + $1.box.midY } / count
            let font = UIFont(name: "Helvetica", size: height) ?? UIFont.systemFont(ofSize: height)
            let attributes: [NSAttributedString.Key: Any] = [.font: font]
            let top = (1 - midY) * page.height - font.lineHeight / 2
            for (index, line) in row.enumerated() {
                let width = (line.text as NSString).size(withAttributes: attributes).width
                guard width > 0 else { continue }
                let drawn = index < row.count - 1 ? line.text + " " : line.text
                context.saveGState()
                context.translateBy(x: line.box.minX * page.width, y: top)
                context.scaleBy(x: line.box.width * page.width / width, y: 1)
                (drawn as NSString).draw(at: .zero, withAttributes: attributes)
                context.restoreGState()
            }
        }
    }
}
