// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "CityRaceAPI",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [
        .library(name: "CityRaceAPI", targets: ["CityRaceAPI"])
    ],
    targets: [
        .target(name: "CityRaceAPI"),
        .testTarget(name: "CityRaceAPITests", dependencies: ["CityRaceAPI"]),
    ]
)
