// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "OfflineStore",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [
        .library(name: "OfflineStore", targets: ["OfflineStore"])
    ],
    dependencies: [
        // SQLite with explicit migrations, WAL and background-safe writes (ADR-0002).
        .package(url: "https://github.com/groue/GRDB.swift.git", from: "7.12.1"),
        .package(path: "../RaceEngine"),
    ],
    targets: [
        .target(
            name: "OfflineStore",
            dependencies: [
                .product(name: "GRDB", package: "GRDB.swift"),
                "RaceEngine",
            ]),
        .testTarget(name: "OfflineStoreTests", dependencies: ["OfflineStore"]),
    ]
)
