// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "OfflineStore",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [
        .library(name: "OfflineStore", targets: ["OfflineStore"])
    ],
    targets: [
        .target(name: "OfflineStore"),
        .testTarget(name: "OfflineStoreTests", dependencies: ["OfflineStore"]),
    ]
)
