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
}

// Seed returns the built-in v1 rule set (spec §4).
func Seed() []Rule {
	return []Rule{
		{ID: "xcode-deriveddata", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/DerivedData"}, Safety: findings.Safe,
			What: "Xcode build output and indexes", Cost: "Next build per project is slower (full rebuild)"},
		{ID: "xcode-devicesupport", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/iOS DeviceSupport", "~/Library/Developer/Xcode/watchOS DeviceSupport", "~/Library/Developer/Xcode/tvOS DeviceSupport"}, Safety: findings.Safe,
			What: "Debug symbols copied from connected devices", Cost: "Recreated next time each device is connected"},
		{ID: "xcode-caches", Category: "Xcode", Match: []string{"~/Library/Caches/com.apple.dt.Xcode"}, Safety: findings.Safe,
			What: "Xcode download and tooling caches", Cost: "Re-downloaded on demand"},
		{ID: "xcode-archives", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/Archives"}, Safety: findings.Review,
			What: "App archives from Product > Archive", Cost: "dSYMs and re-distribution of those builds are lost"},
		{ID: "simulator-devices", Category: "Simulators", Match: []string{"~/Library/Developer/CoreSimulator/Devices"}, Safety: findings.Review,
			What: "iOS/watchOS/tvOS simulator devices and their data", Cost: "Simulators reset; installed apps and their data are gone"},
		{ID: "simulator-caches", Category: "Simulators", Match: []string{"~/Library/Developer/CoreSimulator/Caches"}, Safety: findings.Safe,
			What: "Simulator runtime caches", Cost: "Recreated on next simulator boot"},
		{ID: "gradle-caches", Category: "Android / Gradle", Match: []string{"~/.gradle/caches", "~/.gradle/daemon", "~/.gradle/wrapper"}, Safety: findings.Safe,
			What: "Gradle dependency cache, daemon logs and wrapper distributions", Cost: "Dependencies re-download on next build (gradle.properties is never touched)"},
		{ID: "android-avd", Category: "Android / Gradle", Match: []string{"~/.android/avd"}, Safety: findings.Review,
			What: "Android emulator virtual devices", Cost: "Emulators reset; must be recreated in AVD Manager"},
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
		{ID: "pods-dirs", Category: "CocoaPods / SPM", Match: []string{"**/Pods"}, Guards: []string{"Podfile"}, Safety: findings.Safe,
			What: "Installed CocoaPods dependencies", Cost: "pod install restores them"},
		{ID: "cocoapods-cache", Category: "CocoaPods / SPM", Match: []string{"~/Library/Caches/CocoaPods"}, Safety: findings.Safe,
			What: "CocoaPods download cache", Cost: "Pods re-download on next install"},
		{ID: "spm-build-dirs", Category: "CocoaPods / SPM", Match: []string{"**/.build"}, Guards: []string{"Package.swift"}, Safety: findings.Safe,
			What: "Swift Package Manager build directory", Cost: "SPM re-resolves and rebuilds (covers Tuist/.build)"},
		{ID: "cargo-registry", Category: "Rust", Match: []string{"~/.cargo/registry"}, Safety: findings.Safe,
			What: "Cargo crate registry cache", Cost: "Crates re-download on next build"},
		{ID: "cargo-target-dirs", Category: "Rust", Match: []string{"**/target"}, Guards: []string{"Cargo.toml"}, Safety: findings.Safe,
			What: "Rust project build output", Cost: "Next build of that project is a full rebuild"},
		{ID: "go-mod-cache", Category: "Go", Match: []string{"~/go/pkg/mod"}, Safety: findings.Safe,
			What: "Go module cache", Cost: "Modules re-download on next build"},
		{ID: "pip-cache", Category: "Python", Match: []string{"~/Library/Caches/pip"}, Safety: findings.Safe,
			What: "pip download cache", Cost: "Packages re-download on next install"},
		{ID: "venv-dirs", Category: "Python", Match: []string{"**/.venv"}, Guards: []string{"pyproject.toml", "requirements.txt"}, Safety: findings.Review,
			What: "Python virtual environment", Cost: "Recreate manually (python -m venv + reinstall deps)"},
		{ID: "docker-vm", Category: "Docker", Match: []string{"~/Library/Containers/com.docker.docker/Data/vms"}, Safety: findings.Review,
			What: "Docker Desktop VM disk", Cost: "ALL images, containers and volumes are lost; re-pull everything"},
		{ID: "colima", Category: "Docker", Match: []string{"~/.colima"}, Safety: findings.Review,
			What: "Colima VM and images", Cost: "VM and all images are lost; colima start recreates from scratch"},
		{ID: "homebrew-cache", Category: "Homebrew", Match: []string{"~/Library/Caches/Homebrew"}, Safety: findings.Safe,
			What: "Homebrew download cache", Cost: "Formulae re-download on next install/upgrade"},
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
