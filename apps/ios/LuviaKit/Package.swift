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
    ]
)
