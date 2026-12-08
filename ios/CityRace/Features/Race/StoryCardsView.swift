import AVFoundation
import AppFlow
import SwiftUI
import UIKit

/// A stop's story or reward: text, pictures and audio. Pictures and audio are files of the bundle
/// on this phone, so they work without a connection. A file that is not there, or that the phone
/// cannot read, leaves its alt text or transcript in its place.
struct StoryCardsView: View {
    let cards: [StoryCard]
    let runner: RaceRunner

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(cards.enumerated()), id: \.offset) { _, card in
                if let heading = card.heading {
                    Text(heading)
                        .font(.subheadline.bold())
                }
                if card.type == StoryCard.image {
                    PictureCard(card: card, runner: runner)
                } else if card.type == StoryCard.audio {
                    AudioCard(card: card, runner: runner)
                } else if let body = card.body {
                    Text(body)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

private struct PictureCard: View {
    let card: StoryCard
    let runner: RaceRunner
    @State private var image: UIImage?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let image {
                Image(uiImage: image)
                    .resizable()
                    .scaledToFit()
                    .accessibilityLabel(card.description ?? "")
            } else {
                Text(card.description ?? "This picture is not on this phone.")
                    .font(.callout)
            }
            if let caption = card.body {
                Text(caption)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        .task(id: card.assetID) {
            guard let id = card.assetID, let file = await runner.assetFile(id) else { return }
            image = UIImage(contentsOfFile: file.path)
        }
    }
}

private struct AudioCard: View {
    let card: StoryCard
    let runner: RaceRunner
    @State private var player: AVAudioPlayer?
    @State private var looked = false
    @State private var playing = false
    @State private var showTranscript = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if player != nil {
                Button(playing ? "Pause" : "Play", systemImage: playing ? "pause.fill" : "play.fill") {
                    play(!playing)
                }
                .buttonStyle(.bordered)
            } else if looked {
                Text("This audio cannot be played on this phone.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            if let transcript = card.description {
                // Without the audio the transcript is the story, so it is open from the start.
                if showTranscript || (looked && player == nil) {
                    Text(transcript)
                        .font(.callout)
                }
                if player != nil {
                    Button(showTranscript ? "Hide the transcript" : "Read the transcript") {
                        showTranscript.toggle()
                    }
                    .font(.footnote)
                }
            }
        }
        .task(id: card.assetID) {
            if let id = card.assetID, let file = await runner.assetFile(id) {
                // The bundle's files are named by their checksum, so the type comes from the map.
                player = try? AVAudioPlayer(contentsOf: file, fileTypeHint: Self.fileType(card.mimeType))
            }
            looked = true
            if card.autoplay { play(true) }
            // The player reports its end only to a delegate; looking twice a second is enough for a button.
            while !Task.isCancelled {
                try? await Task.sleep(for: .milliseconds(500))
                if playing, player?.isPlaying == false { playing = false }
            }
        }
        .onDisappear { play(false) }
    }

    private func play(_ on: Bool) {
        guard let player else { return }
        if on {
            // A story the racer asked to hear plays with the ring switch off too.
            try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .spokenAudio)
            try? AVAudioSession.sharedInstance().setActive(true)
            playing = player.play()
        } else {
            player.pause()
            playing = false
        }
    }

    private static func fileType(_ mimeType: String?) -> String? {
        switch mimeType ?? "" {
        case "audio/mp4", "audio/m4a", "audio/x-m4a", "audio/aac": return AVFileType.m4a.rawValue
        case "audio/mpeg", "audio/mp3": return AVFileType.mp3.rawValue
        case "audio/wav", "audio/x-wav": return AVFileType.wav.rawValue
        default: return nil
        }
    }
}
