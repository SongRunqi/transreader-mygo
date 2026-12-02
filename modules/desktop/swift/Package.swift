// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Desktop",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Desktop", type: .dynamic, targets: ["Desktop"])],
    dependencies: [],
    targets: [
        .target(name: "Desktop"),
    ],
    swiftLanguageModes: [.v5]
)
