# CityRace for iOS

Swift 6, SwiftUI, iOS 17+. Open `CityRace.xcodeproj` in Xcode 16 or newer.

```
CityRace/            the app target (every file in this folder is part of it)
Packages/
  RaceEngine/        the race rules in pure Swift; passes the shared vectors in contracts/examples
  OfflineStore/      SQLite (GRDB): bundle and asset cache, outbox, breadcrumbs, race state, sync
  LocationKit/       CoreLocation and CoreMotion behind protocols (not used by the app yet)
  CityRaceAPI/       API client and DTOs
  AppFlow/           everything behind the screens, tested without a simulator: the flow from a cold
                     start to a running race, and the race in play (session, sync runner, photo
                     uploads); the SwiftUI views in CityRace/ only draw its state
```

A debug build talks to `make backend-run` on the same Mac (`http://localhost:8080`) and offers sign-in
by email, which only development servers accept. Point any build at another server with the launch
argument `-CityRaceAPIBaseURL https://...`. Sign in with Apple needs the capability on the app id
(a paid developer team); without one, remove `CityRace/CityRace.entitlements` from the build settings
locally and use the email sign-in.

At each stop the race screen tells the stop's story (text, pictures and audio from the bundle on
the phone) before the challenge, and shows its reward card after it. The race screen shows a map (MapKit) with the stops that are no longer locked, the racer, and the
teammates who share a position. During a race the app keeps following the racer with the phone locked or another app in front
(location background mode with a `CLBackgroundActivitySession`; iOS shows its blue location marker). On maps with
movement rules it also asks Core Motion how the racer moves (walking, running, cycling, driving) and
sends that with sync; the simulator has no motion data, so those rules stay quiet there. The simulator has no camera, so
a photo challenge offers the photo library there; set a location with Features > Location to reach
a stop, or use "I'm here" and skip.

Each package builds and tests on its own, without Xcode:

```bash
swift test --package-path ios/Packages/RaceEngine
```

`make ios-test` runs every package's tests and builds the app for the simulator (macOS only).
Apart from the socket over `URLSession` in `CityRaceAPI`, the packages have no Apple-only code, so
their tests also run on Linux (`OfflineStore` needs the SQLite headers there,
`apt-get install libsqlite3-dev`):

```bash
docker run --rm -v "$PWD":/repo -w /repo swift:6.1 swift test --package-path ios/Packages/RaceEngine --scratch-path /tmp/build
```

Formatting is `swift format` with `ios/.swift-format`:

```bash
swift format lint --strict --recursive --configuration ios/.swift-format ios
```
