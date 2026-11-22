# Windows accessibility: elements freed while UI Automation still holds them (crash)

**Fyne version:** v2.8.1, built with `-tags accessibility`
**Platform:** Windows

## Summary

When the set of accessible elements on a window changes, `WinAccessibilityUpdate` in `internal/driver/glfw/accessibility_windows.c` frees the old child elements with `free()`. It doesn't check their COM reference count.

Those elements are UI Automation providers handed out to clients. A client that still holds one later calls `Release`, or a method, on freed memory. The result is heap corruption and the process ends.

In our application (No-Game), this showed up as the app closing as soon as a timer was started. Starting a timer swaps one view of a panel for another, so the set of buttons changes.

## Where

`WinAccessibilityUpdate`, the `structureChanged` branch:

```c
if (structureChanged) {
    // Free old children
    for (int i = 0; i < g_root->childCount; i++) {
        free(g_root->children[i]->name);
        free(g_root->children[i]);
    }
```

Elements are created with `refCount = 1` (`createElement`). `S_AddRef` and `S_Release` (and their fragment equivalents) adjust that count, and `S_Release` frees the element when it reaches 0. The tree's own `free()` above ignores references that clients have taken.

These steps reach that code on any Windows machine with a UI Automation client running:

1. A client receives a child element (navigation, `ElementProviderFromPoint`, a focus event) and AddRefs it.
2. The window's content changes so that the element list's count, names or roles differ. In our case that was a panel switching views.
3. `WinAccessibilityUpdate` frees the old children.
4. The client's later `Release`, or any call into the provider, touches freed memory. When the count drops to 0, `S_Release` calls `free` a second time.

Such clients include Narrator, NVDA, Magnifier, Voice Access, text and input services, and many assistive and productivity tools.

The provider options are `ServerSideProvider | UseComThreading`. Those calls can also arrive while the UI thread is rebuilding the list, so there's a race between the update and the client calls too.

## Suggested fix

1. **Drop references instead of freeing.** When replacing the children, call the element's own `Release` (on the tree's reference) instead of `free()`. Each element is then freed only when its last holder lets go.
2. **Detach old elements before releasing them.** Mark each old element as detached (for example, clear `parent` and set a `dead` flag). Its methods should then return `UIA_E_ELEMENTNOTAVAILABLE` rather than reading the tree.
3. **Guard the shared state with a lock.** `g_root->children`, `g_staging` and `g_focusedIndex` are read by provider methods and written by the update, so a critical section around both sides would remove the race.

The positions-only path (`else` branch) also frees the staging elements with `free()`. That's safe today because they were never handed out. It should use the same release path so the rule is uniform.

## Reproduce

We haven't reproduced this under a debugger, so this is the expected way to trigger it:

1. Build any app with `-tags accessibility`.
2. Show two views on a button-bearing panel, and switch between them (`Hide`/`Show`) once a second.
3. Run it on Windows with Narrator (or Accessibility Insights) open and pointed at the window.

The process should end within a few switches, with exception `0xC0000005` or heap corruption (`0xC0000374`).

## Until it's fixed

We've left `-tags accessibility` out of our builds. The screen-reader walk proposed in `ISSUE.md` only matters once this crash is fixed.
