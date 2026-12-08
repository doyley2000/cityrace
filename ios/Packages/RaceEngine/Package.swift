// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "RaceEngine",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [
        .library(name: "RaceEngine", targets: ["RaceEngine"])
    ],
    targets: [
        .target(name: "RaceEngine"),
        .testTarget(name: "RaceEngineTests", dependencies: ["RaceEngine"]),
    ]
)
