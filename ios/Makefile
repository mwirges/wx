# wx iOS shell (SwiftUI). No team ID or certs in the repo.
# Debug build / ui-test: dynamic simulator lookup (or env override), signing off.
# archive: unsigned Release device .xcarchive (generic/platform=iOS). Does not export or upload.
# Local App Group entitlements live in WxIOS.entitlements and WxWidget.entitlements.
XCODEGEN ?= /opt/homebrew/bin/xcodegen
SCHEME   := WxIOS
CONFIG   := Debug
DERIVED  := build

define SIM_LOOKUP_PY
import json, re, subprocess, sys
kind = sys.argv[1]
data = json.loads(subprocess.check_output(["xcrun", "simctl", "list", "devices", "available", "-j"]))
def ios_ver(rt):
    m = re.search(r"iOS-(\d+)-(\d+)", rt)
    return tuple(map(int, m.groups())) if m else (0, 0)
cands = []
for rt, devs in data.get("devices", {}).items():
    if "iOS-" not in rt:
        continue
    for d in devs:
        name = d.get("name", "")
        if not d.get("isAvailable") or kind not in name:
            continue
        booted = 1 if d.get("state") == "Booted" else 0
        pref = 2 if (name == "iPhone 17" or name == "iPad Pro 11-inch (M5)") else (1 if "Pro" in name else 0)
        cands.append((booted, ios_ver(rt), pref, name, d["udid"]))
cands.sort(reverse=True)
print(cands[0][-1] if cands else "")
endef

comma := ,
empty :=
space := $(empty) $(empty)

ifdef IOS_SIMULATOR
IOS_SIM_ID ?= $(patsubst id=%,%,$(filter id=%,$(subst $(comma),$(space),$(IOS_SIMULATOR))))
else
IOS_SIM_ID ?= $(shell python3 -c '$(SIM_LOOKUP_PY)' 'iPhone')
IOS_SIMULATOR := platform=iOS Simulator,id=$(IOS_SIM_ID)
endif

ifdef IPAD_SIMULATOR
IPAD_SIM_ID ?= $(patsubst id=%,%,$(filter id=%,$(subst $(comma),$(space),$(IPAD_SIMULATOR))))
else
IPAD_SIM_ID ?= $(shell python3 -c '$(SIM_LOOKUP_PY)' 'iPad')
IPAD_SIMULATOR := platform=iOS Simulator,id=$(IPAD_SIM_ID)
endif

APP := $(DERIVED)/Build/Products/$(CONFIG)-iphonesimulator/wx.app
SIGN_OVERRIDES := CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO CODE_SIGN_IDENTITY= DEVELOPMENT_TEAM=
ARCHIVE := $(DERIVED)/WxIOS.xcarchive
ARCHIVE_DERIVED := $(DERIVED)/archive-derived

.DEFAULT_GOAL := build

.PHONY: project build sim ui-test check-app archive

## project: Regenerate the Xcode project via xcodegen
project:
	$(XCODEGEN) generate --spec project.yml

## build: xcodegen + xcodebuild for the resolved iPhone simulator, no signing
build: project
	@test -n "$(IOS_SIM_ID)" || (echo "ios: no available iPhone simulator found" >&2; exit 1)
	xcodebuild -project WxIOS.xcodeproj -scheme $(SCHEME) -configuration $(CONFIG) \
	  -destination '$(IOS_SIMULATOR)' -derivedDataPath $(DERIVED) \
	  $(SIGN_OVERRIDES) build
	@$(MAKE) check-app

## check-app: Bundle id, When-In-Use purpose string, and no Always / entitlements
check-app:
	@set -eu; \
	INFO="$(APP)/Info.plist"; \
	test -f "$$INFO"; \
	id="$$(plutil -extract CFBundleIdentifier raw -o - "$$INFO")"; \
	test "$$id" = "com.mwirges.wx.ios"; \
	family="$$(plutil -extract UIDeviceFamily json -o - "$$INFO" | tr -d '[:space:]')"; \
	test "$$family" = "[1,2]"; \
	plutil -extract NSLocationWhenInUseUsageDescription raw -o - "$$INFO" >/dev/null; \
	if plutil -extract NSLocationAlwaysAndWhenInUseUsageDescription raw -o - "$$INFO" >/dev/null 2>&1; then \
	  echo "ios: NSLocationAlwaysAndWhenInUseUsageDescription is set" >&2; exit 1; \
	fi; \
	if plutil -extract NSLocationAlwaysUsageDescription raw -o - "$$INFO" >/dev/null 2>&1; then \
	  echo "ios: NSLocationAlwaysUsageDescription is set" >&2; exit 1; \
	fi; \
	if find "$(APP)" -name '*.entitlements' | grep -q .; then \
	  echo "ios: entitlements file in the app bundle" >&2; exit 1; \
	fi; \
	for name in forecast nowcast radar spc tropics; do \
	  if ! find "$(APP)" -name "$$name.json" | grep -q .; then \
	    echo "ios: missing fixture $$name.json" >&2; exit 1; \
	  fi; \
	done; \
	live="$$(plutil -extract NSSupportsLiveActivities raw -o - "$$INFO")"; \
	test "$$live" = "true"; \
	APPEX="$$(find "$(APP)/PlugIns" -maxdepth 1 -name '*.appex' | head -1)"; \
	test -n "$$APPEX"; \
	test -f "$$APPEX/Info.plist"; \
	wid="$$(plutil -extract CFBundleIdentifier raw -o - "$$APPEX/Info.plist")"; \
	test "$$wid" = "com.mwirges.wx.ios.widget"; \
	wfamily="$$(plutil -extract UIDeviceFamily json -o - "$$APPEX/Info.plist" | tr -d '[:space:]')"; \
	test "$$wfamily" = "[1,2]"; \
	point="$$(plutil -extract NSExtension.NSExtensionPointIdentifier raw -o - "$$APPEX/Info.plist")"; \
	test "$$point" = "com.apple.widgetkit-extension"; \
	test -f "$$APPEX/WxWidget"; \
	if find "$$APPEX" -name 'WxCore*' | grep -q .; then \
	  echo "ios: widget links WxCore" >&2; exit 1; \
	fi; \
	bytes="$$(wc -c < "$$APPEX/WxWidget" | tr -d ' ')"; \
	if [ "$$bytes" -gt 8388608 ]; then \
	  echo "ios: widget binary is $$bytes bytes" >&2; exit 1; \
	fi; \
	echo "ios app ok $$id family $$family widget $$wid family $$wfamily simulator $(IOS_SIM_ID)"

## sim: Install and launch on the resolved iPhone simulator. Fixture data, no live NWS.
sim: build
	xcrun simctl boot "$(IOS_SIM_ID)" >/dev/null 2>&1 || true
	xcrun simctl bootstatus "$(IOS_SIM_ID)" -b
	xcrun simctl install "$(IOS_SIM_ID)" "$(APP)"
	SIMCTL_CHILD_WX_FIXTURE=1 \
	SIMCTL_CHILD_WX_UI_TEST=1 \
	SIMCTL_CHILD_WX_SKIP_LOCATION=1 \
	SIMCTL_CHILD_WX_DEFAULT_LOCATION="New Haven, IN" \
	xcrun simctl launch --terminate-running-process "$(IOS_SIM_ID)" com.mwirges.wx.ios

## ui-test: iPhone unit + widget + shell UI tests, then the iPad split.
ui-test: build
	@test -n "$(IOS_SIM_ID)" || (echo "ios: no available iPhone simulator found" >&2; exit 1)
	@test -n "$(IPAD_SIM_ID)" || (echo "ios: no available iPad simulator found" >&2; exit 1)
	xcodebuild -project WxIOS.xcodeproj -scheme $(SCHEME) -configuration $(CONFIG) \
	  -destination '$(IOS_SIMULATOR)' -derivedDataPath $(DERIVED) \
	  -parallel-testing-enabled NO \
	  -maximum-concurrent-test-simulator-destinations 1 \
	  -only-testing:WxWidgetTests \
	  -only-testing:WxIOSTests \
	  -only-testing:WxIOSUITests \
	  -skip-testing:WxIOSUITests/WxPadSplitUITests \
	  $(SIGN_OVERRIDES) test
	xcodebuild -project WxIOS.xcodeproj -scheme $(SCHEME) -configuration $(CONFIG) \
	  -destination '$(IPAD_SIMULATOR)' -derivedDataPath $(DERIVED) \
	  -parallel-testing-enabled NO \
	  -maximum-concurrent-test-simulator-destinations 1 \
	  -only-testing:WxIOSUITests/WxPadSplitUITests \
	  $(SIGN_OVERRIDES) test

## archive: Unsigned Release device xcarchive, then check bundle contents. No export.
archive: project
	@test -f ../build/WxCore.xcframework/ios-arm64/libwxcore.a || \
	  (echo "ios: missing device slice ../build/WxCore.xcframework/ios-arm64/libwxcore.a" >&2; exit 1)
	@sed -i '' 's/revealArchiveInOrganizer = "YES"/revealArchiveInOrganizer = "NO"/' \
	  WxIOS.xcodeproj/xcshareddata/xcschemes/WxIOS.xcscheme
	rm -rf "$(ARCHIVE)"
	xcodebuild -project WxIOS.xcodeproj -scheme $(SCHEME) -configuration Release \
	  -destination 'generic/platform=iOS' \
	  -archivePath "$(ARCHIVE)" \
	  -derivedDataPath "$(ARCHIVE_DERIVED)" \
	  $(SIGN_OVERRIDES) \
	  ENABLE_BITCODE=NO \
	  DEBUG_INFORMATION_FORMAT=dwarf-with-dsym \
	  VALIDATE_PRODUCT=NO \
	  archive
	@../scripts/ios-archive-check.sh "$(CURDIR)/$(ARCHIVE)"
