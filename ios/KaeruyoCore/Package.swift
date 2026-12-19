// swift-tools-version: 6.2
import PackageDescription

let package = Package(
    name: "KaeruyoCore",
    platforms: [.iOS(.v18), .macOS(.v15)],
    products: [.library(name: "KaeruyoCore", targets: ["KaeruyoCore"])],
    targets: [
        .target(name: "KaeruyoCore"),
        .testTarget(name: "KaeruyoCoreTests", dependencies: ["KaeruyoCore"]),
    ]
)
