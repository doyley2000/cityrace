import AppFlow
import RaceEngine
import SwiftUI
import UIKit

/// The race in play: the clock, the stop to find, its challenge, and the route.
struct RaceView: View {
    let model: AppModel
    let runner: RaceRunner
    let racing: Racing

    @State private var confirmSkip = false
    @State private var confirmAbandon = false
    @State private var unreadable = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if let display = runner.display {
                    content(display)
                } else if unreadable {
                    EndedView(text: "This race is not on this phone any more.") {
                        Task { await model.closeRace() }
                    }
                } else {
                    ProgressView()
                        .frame(maxWidth: .infinity)
                }
            }
            .padding(24)
        }
        .navigationTitle(racing.mapTitle)
        .navigationBarTitleDisplayMode(.inline)
        // Runs for as long as the race is on screen: positions in, display out, sync in the background.
        .task(id: racing.raceID) {
            guard let me = model.state.user?.id else { return }
            let opened = await runner.run(race: racing, me: me, positions: RaceLocation.positions())
            if !opened && !Task.isCancelled { unreadable = true }
        }
        // Maps with movement rules want to know how the racer moves; iOS asks for "Motion & Fitness" here.
        .task(id: runner.display?.recordsMotion == true ? racing.raceID : "") {
            guard runner.display?.recordsMotion == true else { return }
            for await reading in RaceMotion.activities() {
                await runner.onActivity(reading.activity, confidence: reading.confidence)
            }
        }
        .alert("Skip this stop?", isPresented: $confirmSkip) {
            Button("Skip", role: .destructive) {
                Task { await runner.skip() }
            }
            Button("Keep racing", role: .cancel) {}
        } message: {
            Text("It adds \(runner.display?.skipPenaltySeconds ?? 0) seconds to your time.")
        }
        .alert("Give up this race?", isPresented: $confirmAbandon) {
            Button("Give up", role: .destructive) {
                Task { await model.abandonRace() }
            }
            Button("Keep racing", role: .cancel) {}
        } message: {
            Text("It will not count, and this cannot be undone.")
        }
    }

    @ViewBuilder
    private func content(_ display: RaceDisplay) -> some View {
        RaceClockView(runner: runner, display: display)
        if display.unsynced > 0 {
            Text("\(display.unsynced) actions waiting to send. They are safe on this phone.")
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
        if let message = display.message {
            Text(message)
                .font(.body.weight(.medium))
                .foregroundStyle(Color.accentColor)
        }
        ErrorLine(state: model.state)

        if display.finish == nil && !display.closed && !display.pins.isEmpty {
            RaceMapView(pins: display.pins, teammates: RaceMap.teammates(runner.team, now: Date()))
        }

        if let reward = display.reward {
            VStack(alignment: .leading, spacing: 10) {
                Text("\(reward.title): done")
                    .font(.headline)
                StoryCardsView(cards: reward.cards, runner: runner)
                Button("Put away") {
                    Task { await runner.dismissReward() }
                }
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 12))
        }

        if let finish = display.finish {
            FinishView(
                finish: finish,
                busy: model.state.busy,
                onResult: { Task { await model.showResult() } },
                onDone: { Task { await model.closeRace() } }
            )
        } else if display.closed {
            EndedView(text: "This race has been ended.") {
                Task { await model.closeRace() }
            }
        } else if let current = display.current {
            StopCard(runner: runner, stop: current, skipPenaltySeconds: display.skipPenaltySeconds) {
                confirmSkip = true
            }
        } else if display.timeLimitSeconds > 0 && display.elapsedMs / 1000 >= Int64(display.timeLimitSeconds) {
            EndedView(text: "Time is up.") {
                Task { await model.closeRace() }
            }
        } else {
            Text("Waiting for the next stop to open.")
        }

        TeamSection(team: runner.team) { on in
            Task { await runner.setSharing(on) }
        }

        Text("Route")
            .font(.headline)
            .padding(.top, 8)
        ForEach(display.stops) { stop in
            RouteRow(stop: stop, isCurrent: stop.id == display.current?.id) {
                Task { await runner.select(stop.id) }
            }
        }
        if display.finish == nil && !display.closed {
            Button("Give up this race", role: .destructive) {
                confirmAbandon = true
            }
            .disabled(model.state.busy)
            .padding(.top, 8)
        }
    }
}

/// The race clock, ticking on its own between actions, with what has been added to or taken off it.
private struct RaceClockView: View {
    let runner: RaceRunner
    let display: RaceDisplay

    var body: some View {
        HStack(alignment: .lastTextBaseline, spacing: 12) {
            if let finish = display.finish {
                clock(Int64(finish.rawSeconds))
            } else if display.closed {
                clock(display.elapsedMs / 1000)
            } else {
                TimelineView(.periodic(from: Date(), by: 0.5)) { _ in
                    clock(runner.elapsedMs() / 1000)
                }
            }
            if display.penaltySeconds > 0 {
                Text("+\(display.penaltySeconds) s penalties")
                    .font(.callout)
            }
            if display.bonusSeconds > 0 {
                Text("-\(display.bonusSeconds) s bonus")
                    .font(.callout)
            }
        }
    }

    private func clock(_ seconds: Int64) -> some View {
        Text(RaceFormat.clock(seconds))
            .font(.system(.largeTitle, design: .rounded).weight(.semibold))
            .monospacedDigit()
            .accessibilityLabel("Race time \(RaceFormat.clock(seconds))")
    }
}

/// The stop in play: how to find it until the racer is there, then its challenge.
private struct StopCard: View {
    let runner: RaceRunner
    let stop: CurrentStop
    let skipPenaltySeconds: Int?
    let onSkip: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(stop.title)
                .font(.title2.bold())
            if let challenge = stop.challenge {
                if !stop.arrival.isEmpty {
                    StoryCardsView(cards: stop.arrival, runner: runner)
                }
                ChallengeView(runner: runner, challenge: challenge, stopID: stop.id)
            } else {
                finding
            }
            ForEach(stop.hints) { hint in
                if let text = hint.text {
                    Text("Hint: \(text)")
                        .font(.callout)
                } else if hint.available {
                    Button("Show a hint (+\(hint.penaltySeconds) s)") {
                        Task { await runner.useHint(hint.index) }
                    }
                }
            }
            if let cost = skipPenaltySeconds {
                Button("Skip this stop (+\(cost) s)", action: onSkip)
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 12))
    }

    @ViewBuilder private var finding: some View {
        if let clue = stop.clue {
            Text(clue)
        }
        if let address = stop.address {
            Text(address)
                .font(.callout)
                .foregroundStyle(.secondary)
        }
        if let distance = stop.distanceM {
            Text("About \(distance) m away")
                .font(.callout)
        }
        if stop.waitingForTeam {
            Text("You are checked in. The stop opens when your team is here.")
                .font(.callout)
        } else {
            Text("The stop opens by itself when you arrive.")
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
        if let cost = stop.manualCheckinPenaltySeconds {
            Button {
                Task { await runner.checkInManually() }
            } label: {
                Text(cost > 0 ? "I'm here (+\(cost) s)" : "I'm here")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
            .controlSize(.large)
        }
    }
}

/// One challenge: a question to type an answer to, a choice to pick, or a photo to take.
private struct ChallengeView: View {
    let runner: RaceRunner
    let challenge: ChallengeDisplay
    let stopID: String

    @State private var answer = ""
    @State private var camera = false

    var body: some View {
        Text(challenge.prompt)
        ForEach(challenge.clues, id: \.self) { clue in
            Text("• \(clue)")
                .font(.callout)
        }
        if let left = challenge.attemptsLeft {
            Text("Attempts left: \(left)")
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
        if challenge.passed {
            Text("You have answered. Waiting for your teammates.")
                .font(.callout)
        } else if challenge.type == "photo" {
            Button {
                camera = true
            } label: {
                Text("Take the photo")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .fullScreenCover(isPresented: $camera) {
                CameraPicker { image in
                    camera = false
                    guard let image else { return }
                    Task { await keep(image) }
                }
                .ignoresSafeArea()
            }
        } else if challenge.answerFormat == "multiple_choice" {
            ForEach(challenge.choices, id: \.id) { choice in
                Button {
                    Task { await runner.answer(choiceID: choice.id) }
                } label: {
                    Text(choice.label)
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
                .controlSize(.large)
            }
        } else {
            TextField("Your answer", text: $answer)
                .textFieldStyle(.roundedBorder)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.done)
                .onSubmit(send)
                .onChange(of: stopID) { answer = "" }
            Button(action: send) {
                Text("Answer")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .disabled(trimmed.isEmpty)
        }
    }

    private var trimmed: String { answer.trimmingCharacters(in: .whitespacesAndNewlines) }

    private func send() {
        let text = String(trimmed.prefix(200))
        guard !text.isEmpty else { return }
        answer = ""
        Task { await runner.answer(text: text) }
    }

    /// Writes the photo where the uploader looks for it; the answer names it and syncs on its own.
    private func keep(_ image: UIImage) async {
        guard let target = runner.newPhoto(), let data = RaceFormat.jpeg(image) else { return }
        do {
            try data.write(to: target.file, options: .atomic)
        } catch {
            return
        }
        await runner.photoTaken(mediaID: target.mediaID)
    }
}

private struct RouteRow: View {
    let stop: StopLine
    let isCurrent: Bool
    let onSelect: () -> Void

    var body: some View {
        HStack {
            Text(stop.state == .locked ? "Locked stop" : stop.title)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(RaceFormat.status(stop.state, penaltySeconds: stop.penaltySeconds))
                .font(.footnote)
                .foregroundStyle(.secondary)
            if (stop.state == .visible || stop.state == .unlocked) && !isCurrent {
                Button("Go here", action: onSelect)
                    .font(.footnote)
            }
        }
    }
}

private struct FinishView: View {
    let finish: Finish
    let busy: Bool
    let onResult: () -> Void
    let onDone: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Finished!")
                .font(.largeTitle.bold())
            Text("Your time: \(RaceFormat.clock(Int64(finish.adjustedSeconds)))")
                .font(.title2)
            Text("On the clock: \(RaceFormat.clock(Int64(finish.rawSeconds)))")
            if finish.penaltySeconds > 0 {
                Text("Penalties: +\(finish.penaltySeconds) s")
            }
            if finish.bonusSeconds > 0 {
                Text("Bonus: -\(finish.bonusSeconds) s")
            }
            Text("The server confirms the final time when everything has been sent.")
                .font(.footnote)
                .foregroundStyle(.secondary)
            Button(action: onResult) {
                Text("See the result")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .disabled(busy)
            Button("Back to the races", action: onDone)
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 12))
    }
}

private struct EndedView: View {
    let text: String
    let onDone: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(text)
                .font(.title2.bold())
            Button(action: onDone) {
                Text("Back to the races")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
        }
    }
}

enum RaceFormat {
    /// 3725 seconds as "1:02:05".
    static func clock(_ seconds: Int64) -> String {
        let total = max(0, seconds)
        return String(format: "%d:%02d:%02d", Int(total / 3600), Int(total % 3600 / 60), Int(total % 60))
    }

    static func status(_ state: StopState, penaltySeconds: Int) -> String {
        let status: String
        switch state {
        case .locked: status = "locked"
        case .visible: status = "find it"
        case .unlocked: status = "challenge open"
        case .completed: status = "done"
        case .skipped: status = "skipped"
        }
        return penaltySeconds > 0 ? "\(status), +\(penaltySeconds) s" : status
    }

    /// A photo as a JPEG no larger than it needs to be to judge it, so it uploads on a weak signal.
    @MainActor
    static func jpeg(_ image: UIImage, longestSide: CGFloat = 2048) -> Data? {
        let longest = max(image.size.width, image.size.height)
        guard longest > 0 else { return nil }
        let scale = min(1, longestSide / longest)
        let size = CGSize(width: (image.size.width * scale).rounded(), height: (image.size.height * scale).rounded())
        let format = UIGraphicsImageRendererFormat.default()
        format.scale = 1
        return UIGraphicsImageRenderer(size: size, format: format).jpegData(withCompressionQuality: 0.8) { _ in
            image.draw(in: CGRect(origin: .zero, size: size))
        }
    }
}
