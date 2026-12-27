// swift-tools-version: 5.9
import PackageDescription

// KoeCode fork: only the Tailcat library and its tests (no benchmark targets).
// TAILCAT_INSECURE_TEST_RELAY lets a loopback test relay skip TLS checks; it is
// defined for Debug builds only, so no release build can honour that flag.
let package = Package(
    name: "tailcat-swift",
    platforms: [.iOS(.v15), .macOS(.v12)],
    products: [
        .library(name: "Tailcat", targets: ["Tailcat"])
    ],
    targets: [
        .target(
            name: "Tailcat",
            swiftSettings: [.define("TAILCAT_INSECURE_TEST_RELAY", .when(configuration: .debug))]
        ),
        .testTarget(
            name: "TailcatTests",
            dependencies: ["Tailcat"],
            swiftSettings: [.define("TAILCAT_INSECURE_TEST_RELAY", .when(configuration: .debug))]
        )
    ]
)
