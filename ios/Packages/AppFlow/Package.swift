// swift-tools-version: 6.0
import PackageDescription

// The logic behind the screens (session, catalogue, lobby, download, start) as an observable model
// with no UIKit or SwiftUI in it, so it is tested on any platform. The app's views only draw it.
let package = Package(
    name: "AppFlow",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [
        .library(name: "AppFlow", targets: ["AppFlow"])
    ],
    dependencies: [
        .package(path: "../CityRaceAPI"),
        .package(path: "../OfflineStore"),
        .package(path: "../RaceEngine"),
    ],
    targets: [
        .target(name: "AppFlow", dependencies: ["CityRaceAPI", "OfflineStore", "RaceEngine"]),
        .testTarget(name: "AppFlowTests", dependencies: ["AppFlow"]),
    ]
)
