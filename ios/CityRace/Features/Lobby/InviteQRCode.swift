import CoreImage.CIFilterBuiltins
import SwiftUI
import UIKit

/// The team's invite link as a QR code. A teammate points their camera at it and the link opens
/// the app on their phone, where `InviteLink` reads the code.
struct InviteQRCode: View {
    let link: String
    @State private var image: UIImage?

    var body: some View {
        VStack {
            if let image {
                Image(uiImage: image)
                    .interpolation(.none)
                    .resizable()
                    .scaledToFit()
                    .frame(width: 200, height: 200)
                    .padding(12)
                    // Scanners want dark on light, also when the phone is in dark mode.
                    .background(Color.white, in: RoundedRectangle(cornerRadius: 8))
                    .accessibilityLabel("QR code of the team's invite link")
            }
        }
        .frame(maxWidth: .infinity)
        .task(id: link) { image = Self.code(link) }
    }

    private static func code(_ text: String) -> UIImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let output = filter.outputImage,
            let rendered = CIContext().createCGImage(output, from: output.extent)
        else { return nil }
        return UIImage(cgImage: rendered)
    }
}
