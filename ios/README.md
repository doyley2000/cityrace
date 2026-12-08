# CityRace for iOS

Swift 6, SwiftUI, iOS 17+. Open `CityRace.xcodeproj` in Xcode 16 or newer.

```
CityRace/            the app target (every file in this folder is part of it)
Packages/
  RaceEngine/        the race rules in pure Swift; passes the shared vectors in contracts/examples
  OfflineStore/      SQLite (GRDB): bundle and asset cache, outbox, breadcrumbs, race state, sync
  LocationKit/       CoreLocation and CoreMotion behind protocols (milestone I5)
  CityRaceAPI/       API client and DTOs
```

Each package builds and tests on its own, without Xcode:

```bash
swift test --package-path ios/Packages/RaceEngine
```

`make ios-test` runs every package's tests and builds the app for the simulator (macOS only).
The packages have no Apple-only code yet, so their tests also run on Linux (`OfflineStore` needs
the SQLite headers there, `apt-get install libsqlite3-dev`):

```bash
docker run --rm -v "$PWD":/repo -w /repo swift:6.1 swift test --package-path ios/Packages/RaceEngine --scratch-path /tmp/build
```

Formatting is `swift format` with `ios/.swift-format`:

```bash
swift format lint --strict --recursive --configuration ios/.swift-format ios
```
