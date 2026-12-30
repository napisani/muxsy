# muxsy's native apps. Each is built into dist/.
#
#   make macos      dist/muxsy.app, signed for this Mac only
#   make run        build it and open it
#   make install    build it into /Applications, or on Linux into ~/.local
#   make linux      dist/muxsy-linux-ARCH.tar.gz, to unpack in ~/.local; from
#                   another system it builds in Docker. LINUX_ARCH=arm64 or amd64
#   make android    dist/muxsy.apk, signed with the debug key unless
#                   ANDROID_KEYSTORE_FILE and the rest name another
#   make ios        dist/muxsy-ios.app, for the simulator
#   make test       what needs no web view, nor any platform's tools

DIST := dist

.PHONY: macos run install linux linux-here android ios test clean

# A Nix shell's compiler and SDK cannot link the app, so name Apple's. The
# command line tools are enough for macOS; iOS needs Xcode.
APPLE_TOOLS = $(shell env -u DEVELOPER_DIR /usr/bin/xcode-select -p)
ios: APPLE_TOOLS = /Applications/Xcode.app/Contents/Developer
APPLE = PATH="/usr/bin:$$PATH" DEVELOPER_DIR="$(APPLE_TOOLS)"
sdk = $(shell PATH="/usr/bin:$$PATH" DEVELOPER_DIR="$(APPLE_TOOLS)" xcrun --sdk $(1) --show-sdk-path)

MACOS_APP := $(DIST)/muxsy.app
macos:
	rm -rf "$(MACOS_APP)" $(DIST)/icon.iconset
	mkdir -p "$(MACOS_APP)/Contents/MacOS" "$(MACOS_APP)/Contents/Resources" $(DIST)/icon.iconset
	$(APPLE) SDKROOT="$(call sdk,macosx)" CC=clang CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=12.0 \
		CGO_CFLAGS=-mmacosx-version-min=12.0 CGO_LDFLAGS=-mmacosx-version-min=12.0 \
		go build -tags production -trimpath -ldflags "-s -w" -o "$(MACOS_APP)/Contents/MacOS/muxsy-app" .
	cp macos/Info.plist "$(MACOS_APP)/Contents/"
	for size in 16 32 128 256 512; do \
		/usr/bin/sips -z $$size $$size assets/icon-macos.png --out $(DIST)/icon.iconset/icon_$${size}x$$size.png >/dev/null; \
		/usr/bin/sips -z $$((size * 2)) $$((size * 2)) assets/icon-macos.png --out $(DIST)/icon.iconset/icon_$${size}x$$size@2x.png >/dev/null; \
	done
	/usr/bin/iconutil -c icns $(DIST)/icon.iconset -o "$(MACOS_APP)/Contents/Resources/icon.icns"
	/usr/bin/codesign --force --sign - "$(MACOS_APP)"

run: macos
	/usr/bin/open "$(MACOS_APP)"

# An app that is running keeps the files it started from, on both.
INSTALLED := /Applications/muxsy.app
ifeq ($(shell uname -s),Linux)
install: linux-here
	mkdir -p "$(HOME)/.local"
	cp -R --remove-destination $(LINUX_DIR)/. "$(HOME)/.local/"
else
install: macos
	rm -rf "$(INSTALLED).new"
	cp -R "$(MACOS_APP)" "$(INSTALLED).new"
	rm -rf "$(INSTALLED)"
	mv "$(INSTALLED).new" "$(INSTALLED)"
endif

LINUX_ARCH ?= $(if $(filter Linux,$(shell uname -s)),$(shell go env GOARCH),amd64)
LINUX_DIR := $(DIST)/linux-$(LINUX_ARCH)
LINUX_IMAGE := muxsy-app-linux-$(LINUX_ARCH)
ifeq ($(shell uname -s),Linux)
linux: linux-here
else
linux:
	docker build -q --platform linux/$(LINUX_ARCH) -t $(LINUX_IMAGE) linux
	docker run --rm --platform linux/$(LINUX_ARCH) -v "$(abspath ..)":/src -w /src/native \
		-v $(LINUX_IMAGE)-go:/go -v $(LINUX_IMAGE)-cache:/root/.cache $(LINUX_IMAGE) \
		make linux-here LINUX_ARCH=$(LINUX_ARCH)
endif

linux-here:
	test "$(LINUX_ARCH)" = "$$(go env GOHOSTARCH)" || { echo "This machine builds $$(go env GOHOSTARCH), not $(LINUX_ARCH)" >&2; exit 1; }
	rm -rf $(LINUX_DIR)
	mkdir -p $(LINUX_DIR)/bin $(LINUX_DIR)/share/applications $(LINUX_DIR)/share/icons/hicolor/scalable/apps
	CGO_ENABLED=1 go build -buildvcs=false -tags production -trimpath -ldflags "-s -w" -o $(LINUX_DIR)/bin/muxsy-app .
	cp linux/com.napisani.muxsy.desktop $(LINUX_DIR)/share/applications/
	cp linux/com.napisani.muxsy.svg $(LINUX_DIR)/share/icons/hicolor/scalable/apps/
	tar -czf $(DIST)/muxsy-linux-$(LINUX_ARCH).tar.gz -C $(LINUX_DIR) bin share

# Wails keeps its Android project inside its module. It is copied from the
# version go.mod pins, and the patch fails when an upgrade moves what it edits.
# The shell finds it, once the recipe has made sure that it is here.
WAILS = $$(go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v3)
FETCH_WAILS = go mod download github.com/wailsapp/wails/v3
ANDROID_HOME ?= $(HOME)/Library/Android/sdk
NDK = $(lastword $(sort $(wildcard $(ANDROID_HOME)/ndk/*)))
ANDROID_CC = $(wildcard $(NDK)/toolchains/llvm/prebuilt/*)/bin/$(1)-linux-android26-clang
PROJECT := $(DIST)/android
RES := $(PROJECT)/app/src/main/res
android:
	test -n "$(NDK)" || { echo "No Android NDK in $(ANDROID_HOME)/ndk" >&2; exit 1; }
	$(FETCH_WAILS)
	rm -rf $(PROJECT)
	mkdir -p $(DIST)
	cp -R "$(WAILS)/internal/commands/build_assets/android" $(PROJECT)
	chmod -R u+w $(PROJECT)
	patch -s -d $(PROJECT) -p1 < android/host.patch
	rm -rf $(RES)/mipmap-*
	cp android/AndroidManifest.xml $(PROJECT)/app/src/main/
	cp -R android/res/. $(RES)/
	GOOS=android GOARCH=arm64 CGO_ENABLED=1 CC="$(call ANDROID_CC,aarch64)" \
		go build -buildmode=c-shared -tags production,android -trimpath -ldflags "-s -w" \
		-o $(PROJECT)/app/src/main/jniLibs/arm64-v8a/libwails.so .
	cd $(PROJECT) && chmod +x gradlew && ANDROID_HOME="$(ANDROID_HOME)" ./gradlew --no-daemon -q assembleRelease
	cp $(PROJECT)/app/build/outputs/apk/release/app-release.apk $(DIST)/muxsy.apk

# Go's archive holds the app and Wails' delegate; Wails' main.m only starts it.
IOS_APP := $(DIST)/muxsy-ios.app
IOS_FLAGS = -isysroot $(call sdk,iphonesimulator) -target arm64-apple-ios16.4-simulator
IOS_FRAMEWORKS := Foundation UIKit WebKit Security CoreFoundation UniformTypeIdentifiers LocalAuthentication \
	UserNotifications AVFoundation CoreLocation CoreMotion SystemConfiguration
ios:
	$(FETCH_WAILS)
	rm -rf $(IOS_APP)
	mkdir -p $(IOS_APP)
	$(APPLE) SDKROOT="$(call sdk,iphonesimulator)" GOOS=ios GOARCH=arm64 CGO_ENABLED=1 CC=clang \
		CGO_CFLAGS="$(IOS_FLAGS)" CGO_LDFLAGS="$(IOS_FLAGS)" \
		go build -buildmode=c-archive -tags production,ios -trimpath -ldflags "-s -w" -o $(DIST)/ios.a .
	$(APPLE) clang $(IOS_FLAGS) $(addprefix -framework ,$(IOS_FRAMEWORKS)) -lresolv -o $(IOS_APP)/muxsy-app \
		"$(WAILS)/internal/commands/build_assets/ios/main.m" -Wl,-force_load,$(DIST)/ios.a
	cp ios/Info.plist $(IOS_APP)/
	cp -R ios/Assets.xcassets $(DIST)/
	cp assets/icon.png $(DIST)/Assets.xcassets/AppIcon.appiconset/
	$(APPLE) xcrun actool $(DIST)/Assets.xcassets --compile $(IOS_APP) --platform iphonesimulator \
		--minimum-deployment-target 16.4 --app-icon AppIcon --output-partial-info-plist $(DIST)/icon.plist >/dev/null
	/usr/libexec/PlistBuddy -c "Merge $(DIST)/icon.plist" $(IOS_APP)/Info.plist
	/usr/bin/codesign --force --sign - $(IOS_APP)

# Wails' modes without cgo let any machine check the types of every platform's
# code but iOS's, which needs Xcode, and that the patch still fits.
test:
	go test ./start
	GOOS=darwin CGO_ENABLED=0 go vet -tags purego . ./start
	GOOS=linux CGO_ENABLED=0 go vet -tags purego . ./start
	GOOS=android GOARCH=arm64 CGO_ENABLED=0 go vet . ./start
	$(FETCH_WAILS)
	patch -s --dry-run -d "$(WAILS)/internal/commands/build_assets/android" -p1 < android/host.patch

clean:
	rm -rf $(DIST)
