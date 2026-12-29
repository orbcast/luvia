// swift-tools-version: 6.0

import PackageDescription

let package = Package(
    name: "LuviaKit",
    platforms: [
        .iOS(.v18),
        .macOS(.v15),
    ],
    products: [
        .library(name: "LuviaCore", targets: ["LuviaCore"]),
        .library(name: "LuviaMedia", targets: ["LuviaMedia"]),
        .library(name: "LuviaDesign", targets: ["LuviaDesign"]),
        .library(name: "LuviaCacheProxy", targets: ["LuviaCacheProxy"]),
        .library(name: "LuviaPlayer", targets: ["LuviaPlayer"]),
    ],
    targets: [
        .target(
            name: "LuviaCore"
        ),
        .target(
            name: "LuviaMedia"
        ),
        .target(
            name: "LuviaDesign"
        ),
        .target(
            name: "LuviaCacheProxy"
        ),
        .target(
            name: "LuviaPlayer",
            dependencies: ["LuviaCore", "LuviaCacheProxy"]
        ),
        .testTarget(
            name: "LuviaCoreTests",
            dependencies: ["LuviaCore"]
        ),
        .testTarget(
            name: "LuviaMediaTests",
            dependencies: ["LuviaMedia"]
        ),
        .testTarget(
            name: "LuviaDesignTests",
            dependencies: ["LuviaDesign"]
        ),
        .testTarget(
            name: "LuviaCacheProxyTests",
            dependencies: ["LuviaCacheProxy"]
        ),
        .testTarget(
            name: "LuviaPlayerTests",
            dependencies: ["LuviaPlayer", "LuviaCore"]
        ),
    ]
)
