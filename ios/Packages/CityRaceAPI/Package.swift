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
        // Fixtures are read from the source tree (see Support.swift), like the shared contract vectors.
        .testTarget(name: "CityRaceAPITests", dependencies: ["CityRaceAPI"], exclude: ["Fixtures"]),
    ]
)
