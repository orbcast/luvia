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
    ],
    targets: [
        .target(
            name: "LuviaCore"
        ),
        .testTarget(
            name: "LuviaCoreTests",
            dependencies: ["LuviaCore"]
        ),
    ]
)
