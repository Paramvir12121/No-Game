# Windows accessibility: screen readers can't reach widgets inside Scroll, AppTabs, Card or custom widgets

**Fyne version:** v2.8.1, built with `-tags accessibility`
**Platform:** Windows (the macOS and Android bridges share the same walk; see "Other platforms")

## Summary

The Windows accessibility bridge only looks inside `*fyne.Container`. It never looks into a widget's renderer. Anything inside a widget is invisible to Narrator or NVDA, even when it implements `fyne.Accessible` (a `widget.Button`, a `widget.Label`). Affected widgets include `container.Scroll`, `AppTabs`, `DocTabs`, `Split`, `widget.Card`, `widget.Form` and any app-defined widget.

Most real layouts put their content in a scroll container or tabs, so a screen reader usually finds only a handful of controls near the root of the window.

## Where

`internal/driver/glfw/accessibility_windows.go`, `collectAccessibleElements`:

```go
// Recurse into container children
if cont, ok := obj.(*fyne.Container); ok {
	for _, child := range cont.Objects {
		w.collectAccessibleElements(child, objPos)
	}
}
```

There's no branch for `fyne.Widget`, so the walk stops at the first widget it meets.

## Reproduce

```go
package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

func main() {
	a := app.New()
	w := a.NewWindow("a11y")
	var items []fyne.CanvasObject
	for _, l := range []string{"A", "B", "C", "D", "E", "F", "G", "H"} {
		items = append(items, widget.NewButton(l, nil))
	}
	w.SetContent(container.NewVBox(
		widget.NewCard("Card", "", widget.NewLabel("In a card")),
		container.NewGridWrap(fyne.NewSize(200, 100), container.NewVScroll(container.NewVBox(items...))),
		container.NewGridWrap(fyne.NewSize(300, 120), container.NewAppTabs(
			container.NewTabItem("T", widget.NewButton("In a tab", nil)))),
	))
	w.Resize(fyne.NewSize(400, 600))
	w.ShowAndRun()
}
```

Build with `go build -tags accessibility`, run it on Windows, and move through the window with Narrator.

**Expected:** "In a card", the buttons visible in the scroll area (A, B, C) and "In a tab".

**Actual:** nothing. Every element sits inside a widget (`Card`, `Scroll`, `AppTabs`), so the walk never reaches it.

## Proposed change

Walk the tree the way the painter does. `internal/driver` already has `WalkVisibleObjectTree`, which:

- descends into containers and widget renderers;
- skips hidden objects;
- tracks the clip rectangle of scroll containers.

The patch adds a small, platform-independent helper on top of it, and points the Windows bridge at it:

```go
// internal/driver/accessibility.go
type AccessibleNode struct {
	Object   fyne.CanvasObject
	Label    string
	Role     fyne.AccessibleRole
	Position fyne.Position // canvas coordinates
	Size     fyne.Size
}

func AccessibleNodes(root fyne.CanvasObject) []AccessibleNode
```

Rules:

1. Every visible object that implements `fyne.Accessible` with a role other than `AccessibleRoleContainer` is listed, whether it sits in a container or in a widget's renderer.
2. An element scrolled fully out of its scroll container's view is left out. One partly in view is trimmed to the visible part, so the screen reader's highlight matches what's on screen.
3. Nothing inside an element is listed: its own label speaks for what it draws. This keeps an accessible custom widget from also reporting the button or label it draws internally.

`accessibility_windows.go` then becomes a loop over `driver.AccessibleNodes(root)` for the content, the menu and each overlay. The C bridge, the roles and the coordinate scaling are unchanged.

The patch is in `accessibility-walk.diff`. It's 3 files, +203/−35, and applies cleanly to v2.8.1:

- `internal/driver/accessibility.go`: new, the walk.
- `internal/driver/accessibility_test.go`: new tests.
- `internal/driver/glfw/accessibility_windows.go`: uses the shared walk.

## Tests

`internal/driver/accessibility_test.go` uses the test app, so it needs no display and no Windows. It covers:

- **Containers (as before):** buttons and labels in containers are listed, and hidden ones aren't.
- **Into widgets:** a button inside a custom widget's renderer and a label inside a `Card` are listed.
- **Not inside an element:** an accessible custom widget is listed once, without the button it draws.
- **Scroll:** only items in view are listed, the set follows `ScrollToBottom`, and positions are trimmed to the view.
- **Tabs:** only the selected tab's content is listed, and switching tabs switches it.

On the reproduction tree above, the current walk lists `[]`. The new one lists `["In a card" "A" "B" "C" "In a tab"]`.

## Performance

`updateAccessibility` already runs after each repaint. `WalkVisibleObjectTree` is the walk the painter and event handling already run several times per frame, and it reuses the renderer cache, so this adds one walk per repainted frame. It's only compiled with `-tags accessibility`.

## Verified

- `go test ./internal/driver/...` passes on Linux. That covers driver, common, embedded, glfw and mobile.
- `go vet` passes for `./internal/driver/glfw`, and with `GOOS=windows CGO_ENABLED=1 -tags accessibility` under MinGW-w64.
- A real application, with scroll areas, tabs and custom widgets, cross-compiled for Windows with `-tags accessibility` against the patched module.

**Not done:** a manual session with Narrator or NVDA on Windows hardware. I'd be glad to do that, or would welcome someone with a Windows setup confirming.

## Other platforms (follow-ups, not in this patch)

- `accessibility_darwin.go` (`collectAccessibilityElements`) and `mobile/accessibility_android.go` (`collectAndroidNodes`) have the same `*fyne.Container`-only recursion. Android's flat model could call `driver.AccessibleNodes` directly. macOS builds a hierarchy, so it would want a tree-shaped variant of the same walk. I can't build or test either here.
- Many widgets that are already reachable don't implement `fyne.Accessible`: `Check`, `Entry`, `Select`, `Slider` and `RadioGroup`. Supporting them needs new roles (check box, edit, combo box, slider) and state (checked, value). That's a separate, larger change, best discussed first.

Happy to turn this into a PR against `develop`, rebased, with a CHANGELOG entry, if the approach looks right.
