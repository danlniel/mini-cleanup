// Package rules defines the data-driven detectors mini-cleanup knows about.
package rules

import "github.com/danlniel/mini-cleanup/internal/findings"

// Rule describes one detectable, explainable, cleanable location.
type Rule struct {
	ID       string
	Category string
	// Match entries: "~/"-prefixed exact paths or "**/name" suffix globs.
	Match []string
	// Guards: any-of file names required in the matched dir's parent
	// (glob rules only). Prevents false positives.
	Guards []string
	Safety findings.Safety
	What   string
	Cost   string
	// PerChild emits one finding per immediate subdirectory instead of one
	// finding for the whole match. Use it for caches stored one directory
	// per version or per device, where the useful decision is "which of
	// these do I still need?" rather than "all or nothing".
	PerChild bool
	// KeepNewest downgrades the N most recently modified children to Review
	// and notes why. PerChild only; 0 leaves every child at Safety.
	KeepNewest int
}

// Seed returns the built-in v1 rule set (spec §4).
func Seed() []Rule {
	return []Rule{
		{ID: "xcode-deriveddata", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/DerivedData"}, Safety: findings.Safe,
			What: "Xcode build output and indexes", Cost: "Next build per project is slower (full rebuild)"},
		{ID: "xcode-devicesupport", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/iOS DeviceSupport", "~/Library/Developer/Xcode/watchOS DeviceSupport", "~/Library/Developer/Xcode/tvOS DeviceSupport"}, Safety: findings.Safe,
			PerChild: true, KeepNewest: 1,
			What: "Debug symbols copied from one device on one OS version", Cost: "Re-copied (slowly) next time that device on that OS is connected"},
		{ID: "xcode-caches", Category: "Xcode", Match: []string{"~/Library/Caches/com.apple.dt.Xcode"}, Safety: findings.Safe,
			What: "Xcode download and tooling caches", Cost: "Re-downloaded on demand"},
		{ID: "xcode-previews", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/UserData/Previews"}, Safety: findings.Safe,
			What: "SwiftUI preview build products", Cost: "First preview per file rebuilds"},
		{ID: "xcode-doc-cache", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/DocumentationCache"}, Safety: findings.Safe,
			What: "Downloaded developer documentation", Cost: "Docs re-download when opened"},
		{ID: "xcode-archives", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/Archives"}, Safety: findings.Review,
			PerChild: true, KeepNewest: 1,
			What: "App archives from one day's Product > Archive runs", Cost: "dSYMs and re-distribution of those builds are lost"},
		{ID: "simulator-devices", Category: "Simulators", Match: []string{"~/Library/Developer/CoreSimulator/Devices"}, Safety: findings.Review,
			What: "iOS/watchOS/tvOS simulator devices and their data", Cost: "Simulators reset; installed apps and their data are gone"},
		{ID: "simulator-caches", Category: "Simulators", Match: []string{"~/Library/Developer/CoreSimulator/Caches"}, Safety: findings.Safe,
			What: "Simulator runtime caches", Cost: "Recreated on next simulator boot"},
		{ID: "gradle-caches", Category: "Android / Gradle", Match: []string{"~/.gradle/caches", "~/.gradle/daemon", "~/.gradle/wrapper"}, Safety: findings.Safe,
			What: "Gradle dependency cache, daemon logs and wrapper distributions", Cost: "Dependencies re-download on next build (gradle.properties is never touched)"},
		{ID: "android-avd", Category: "Android / Gradle", Match: []string{"~/.android/avd"}, Safety: findings.Review,
			What: "Android emulator virtual devices", Cost: "Emulators reset; must be recreated in AVD Manager"},
		{ID: "android-studio-caches", Category: "Android / Gradle", Match: []string{"~/Library/Caches/Google/AndroidStudio*"}, Safety: findings.Safe,
			What: "Index and system caches for one Android Studio version", Cost: "That version re-indexes projects on next open; versions you no longer run cost nothing"},
		{ID: "genymotion-images", Category: "Android / Gradle", Match: []string{"~/.Genymobile/Genymotion/system-images", "~/.Genymobile/Genymotion/ova"}, Safety: findings.Safe,
			What: "Android OS images Genymotion downloaded for its emulators", Cost: "Re-downloaded when a device using that image is next started"},
		{ID: "genymotion-devices", Category: "Android / Gradle", Match: []string{"~/.Genymobile/Genymotion/deployed"}, Safety: findings.Review,
			What: "Genymotion virtual devices", Cost: "Those emulators and everything installed in them are lost"},
		{ID: "gradle-build-dirs", Category: "Android / Gradle", Match: []string{"**/build"}, Guards: []string{"build.gradle", "build.gradle.kts"}, Safety: findings.Safe,
			What: "Gradle project build output", Cost: "Next build of that project is a full rebuild"},
		{ID: "node-modules", Category: "JavaScript", Match: []string{"**/node_modules"}, Guards: []string{"package.json"}, Safety: findings.Safe,
			What: "Installed JavaScript dependencies", Cost: "npm/yarn/pnpm install restores them"},
		{ID: "npm-cache", Category: "JavaScript", Match: []string{"~/.npm"}, Safety: findings.Safe,
			What: "npm download cache", Cost: "Packages re-download on next install"},
		{ID: "yarn-cache", Category: "JavaScript", Match: []string{"~/Library/Caches/Yarn"}, Safety: findings.Safe,
			What: "Yarn download cache", Cost: "Packages re-download on next install"},
		{ID: "pnpm-store", Category: "JavaScript", Match: []string{"~/Library/pnpm/store"}, Safety: findings.Safe,
			What: "pnpm content-addressable store", Cost: "Packages re-download on next install"},
		{ID: "next-build-dirs", Category: "JavaScript", Match: []string{"**/.next"}, Guards: []string{"next.config.js", "next.config.mjs", "next.config.ts", "next.config.cjs"}, Safety: findings.Safe,
			What: "Next.js build output and its incremental cache", Cost: "Next build of that app is a full rebuild"},
		{ID: "jest-cache-dirs", Category: "JavaScript", Match: []string{"**/.jest-cache"}, Guards: []string{"jest.config.js", "jest.config.ts", "jest.config.mjs"}, Safety: findings.Safe,
			What: "Jest transform cache", Cost: "First test run after this is slower"},
		{ID: "node-gyp-cache", Category: "JavaScript", Match: []string{"~/Library/Caches/node-gyp"}, Safety: findings.Safe,
			What: "Node headers kept for building native addons", Cost: "Headers re-download when a native module is rebuilt"},
		{ID: "playwright-browsers", Category: "JavaScript", Match: []string{"~/Library/Caches/ms-playwright"}, Safety: findings.Review,
			What: "Browser binaries downloaded by Playwright", Cost: "Tests fail until npx playwright install is run again"},
		{ID: "pods-dirs", Category: "CocoaPods / SPM", Match: []string{"**/Pods"}, Guards: []string{"Podfile"}, Safety: findings.Safe,
			What: "Installed CocoaPods dependencies", Cost: "pod install restores them"},
		{ID: "cocoapods-cache", Category: "CocoaPods / SPM", Match: []string{"~/Library/Caches/CocoaPods"}, Safety: findings.Safe,
			What: "CocoaPods download cache", Cost: "Pods re-download on next install"},
		{ID: "swiftpm-cache", Category: "CocoaPods / SPM", Match: []string{"~/Library/Caches/org.swift.swiftpm"}, Safety: findings.Safe,
			What: "Swift Package Manager clone and manifest cache", Cost: "Packages re-clone on next resolve"},
		{ID: "spm-build-dirs", Category: "CocoaPods / SPM", Match: []string{"**/.build"}, Guards: []string{"Package.swift"}, Safety: findings.Safe,
			What: "Swift Package Manager build directory", Cost: "SPM re-resolves and rebuilds (covers Tuist/.build)"},
		{ID: "cargo-registry", Category: "Rust", Match: []string{"~/.cargo/registry"}, Safety: findings.Safe,
			What: "Cargo crate registry cache", Cost: "Crates re-download on next build"},
		{ID: "cargo-target-dirs", Category: "Rust", Match: []string{"**/target"}, Guards: []string{"Cargo.toml"}, Safety: findings.Safe,
			What: "Rust project build output", Cost: "Next build of that project is a full rebuild"},
		{ID: "go-mod-cache", Category: "Go", Match: []string{"~/go/pkg/mod"}, Safety: findings.Safe,
			What: "Go module cache", Cost: "Modules re-download on next build"},
		{ID: "go-build-cache", Category: "Go", Match: []string{"~/Library/Caches/go-build"}, Safety: findings.Safe,
			What: "Go build and test cache", Cost: "Next go build/test compiles from scratch"},
		{ID: "gopls-cache", Category: "Go", Match: []string{"~/Library/Caches/gopls"}, Safety: findings.Safe,
			What: "gopls language server index", Cost: "Editor re-indexes Go projects on next open"},
		{ID: "toolchain-gopath", Category: "Go", Match: []string{"~/.asdf/installs/golang/*/packages", "~/.local/share/mise/installs/go/*/packages"}, Safety: findings.Safe,
			What: "GOPATH that asdf and mise place INSIDE a Go toolchain (module cache plus installed binaries)", Cost: "Modules re-download; anything go install-ed under that toolchain must be reinstalled"},
		{ID: "pip-cache", Category: "Python", Match: []string{"~/Library/Caches/pip"}, Safety: findings.Safe,
			What: "pip download cache", Cost: "Packages re-download on next install"},
		{ID: "uv-cache", Category: "Python", Match: []string{"~/.cache/uv"}, Safety: findings.Safe,
			What: "uv download, build and tool cache", Cost: "Packages re-download; a uvx tool running from this cache re-installs on next launch"},
		{ID: "venv-dirs", Category: "Python", Match: []string{"**/.venv"}, Guards: []string{"pyproject.toml", "requirements.txt"}, Safety: findings.Review,
			What: "Python virtual environment", Cost: "Recreate manually (python -m venv + reinstall deps)"},
		{ID: "maven-repo", Category: "Java", Match: []string{"~/.m2/repository"}, Safety: findings.Safe,
			What: "Maven local repository", Cost: "Dependencies re-download on next build"},
		{ID: "dart-analysis-cache", Category: "Dart / Flutter", Match: []string{"~/.dartServer"}, Safety: findings.Safe,
			What: "Dart analysis server index", Cost: "Editor re-analyses Dart projects on next open"},
		{ID: "pub-cache", Category: "Dart / Flutter", Match: []string{"~/.pub-cache"}, Safety: findings.Safe,
			What: "Dart and Flutter package cache", Cost: "Packages re-download on next pub get"},
		{ID: "composer-cache", Category: "PHP", Match: []string{"~/Library/Caches/composer"}, Safety: findings.Safe,
			What: "Composer download cache", Cost: "Packages re-download on next install"},
		{ID: "docker-vm", Category: "Docker", Match: []string{"~/Library/Containers/com.docker.docker/Data/vms"}, Safety: findings.Review,
			What: "Docker Desktop VM disk", Cost: "ALL images, containers and volumes are lost; re-pull everything"},
		{ID: "colima", Category: "Docker", Match: []string{"~/.colima"}, Safety: findings.Review,
			What: "Colima VM and images", Cost: "VM and all images are lost; colima start recreates from scratch"},
		{ID: "homebrew-cache", Category: "Homebrew", Match: []string{"~/Library/Caches/Homebrew"}, Safety: findings.Safe,
			What: "Homebrew download cache", Cost: "Formulae re-download on next install/upgrade"},
		{ID: "app-updater-staging", Category: "macOS", Match: []string{"~/Library/Caches/*.ShipIt"}, Safety: findings.Safe,
			What: "Half-applied app update downloaded by Squirrel/ShipIt", Cost: "That app re-downloads its next update"},
		{ID: "app-caches", Category: "macOS", Match: []string{"~/Library/Caches"}, Safety: findings.Review,
			What: "Per-app caches (aggregate, minus dev caches listed separately)", Cost: "Apps rebuild caches; some re-download data or sign you out"},
		{ID: "logs", Category: "macOS", Match: []string{"~/Library/Logs", "/Library/Logs"}, Safety: findings.Safe,
			What: "Application and system log files", Cost: "Diagnostic history is lost"},
		{ID: "trash", Category: "macOS", Match: []string{"~/.Trash"}, Safety: findings.Review,
			What: "Files already moved to Trash", Cost: "Emptying is IRREVERSIBLE (this is always a permanent empty)"},
		{ID: "ios-backups", Category: "macOS", Match: []string{"~/Library/Application Support/MobileSync/Backup"}, Safety: findings.Review,
			What: "Local iPhone/iPad backups", Cost: "Device backups are lost; re-backup from the device"},
	}
}
