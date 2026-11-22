# Build No-Game. Linux/macOS hosts cross-compile the Windows app with MinGW.
#   make test        run all tests
#   make run         run the app on this OS (Linux works for development)
#   make windows     build dist/NoGame.exe (needs x86_64-w64-mingw32-gcc)
#   make installer   build dist/NoGame-$(VERSION)-setup.exe (needs makensis)
#   make resources   regenerate the Windows icon/manifest resource (.syso)

VERSION ?= 0.1.0
LDFLAGS := -s -w -X main.version=$(VERSION)
WINCC   ?= x86_64-w64-mingw32-gcc
# Fyne's screen-reader support (-tags accessibility) stays off: in Fyne
# 2.8.1 it frees elements Windows may still hold when the controls shown
# change (a session starting), and the app crashes. See
# docs/fyne-proposal/CRASH.md.
TAGS    :=

.PHONY: test run windows installer resources clean

test:
	go vet ./...
	go test -race ./...

run:
	go run ./cmd/nogame

windows:
	mkdir -p dist
	CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=$(WINCC) \
		go build -trimpath -tags "$(TAGS)" -ldflags "-H windowsgui $(LDFLAGS)" -o dist/NoGame.exe ./cmd/nogame

installer: windows
	cd build/windows && makensis -V2 -DVERSION=$(VERSION) installer.nsi

resources:
	cd cmd/nogame && go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --out rsrc --arch amd64

clean:
	rm -rf dist
