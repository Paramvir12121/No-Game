package ui

import (
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Help is in the app, where it is needed: each page's "?" (and F1) opens
// that page's instructions, "What's this?" links open a topic's, and
// Settings → Instructions has them all, with a search, the keyboard
// shortcuts and the getting-started guide (guide.go).

// pageHelp is the topic of each page.
var pageHelp = map[int]string{pageDash: "home", pageTasks: "tasks", pageNotes: "notes", pageSched: "calendar",
	pageLists: "lists", pageStats: "stats", pageSettings: "settings"}

// instructions is Settings → Instructions' list of topics.
type instructions struct {
	acc   *widget.Accordion
	items map[string]*widget.AccordionItem
}

// buildInstructions is Settings → Instructions.
func (u *UI) buildInstructions() fyne.CanvasObject {
	in := &u.instr
	in.items = map[string]*widget.AccordionItem{}
	in.acc = widget.NewAccordion()
	in.acc.MultiOpen = true
	for _, t := range helpTopics {
		it := widget.NewAccordionItem(t.title, helpBody(t))
		in.items[t.key] = it
		in.acc.Append(it)
	}
	search := newEntry()
	search.SetPlaceHolder("Search the instructions")
	search.OnChanged = func(q string) { u.filterInstructions(q) }
	guide := newButtonWithIcon("Show the getting-started guide", theme.HelpIcon(), u.showGuide)
	intro := widget.NewLabel("How No-Game works, page by page. Each page's ? button (or F1) opens its own part.")
	intro.Wrapping = fyne.TextWrapWord
	return container.NewVBox(
		settingsCard("Instructions", container.NewVBox(intro, container.NewHBox(guide), search)),
		settingsCard("", in.acc))
}

// filterInstructions shows the topics with q in them, opened (all of them,
// folded, for no q).
func (u *UI) filterInstructions(q string) {
	in := &u.instr
	q = strings.ToLower(strings.TrimSpace(q))
	in.acc.Items = nil
	for _, t := range helpTopics {
		text := strings.ToLower(t.title + " " + t.text)
		if t.key == "shortcuts" {
			for _, k := range shortcutHelp {
				text += " " + strings.ToLower(k.keys+" "+k.does)
			}
		}
		if q == "" || strings.Contains(text, q) {
			it := in.items[t.key]
			it.Open = q != ""
			in.acc.Items = append(in.acc.Items, it)
		}
	}
	in.acc.Refresh()
	if u.settings != nil {
		u.settings.relayoutTab(tabInstructions)
	}
}

// helpBody is a topic's text: its paragraphs and points, or the keyboard
// shortcuts' table.
func helpBody(t helpTopic) fyne.CanvasObject {
	if t.key == "shortcuts" {
		var items []*widget.FormItem
		for _, k := range shortcutHelp {
			l := widget.NewLabel(k.does)
			l.Wrapping = fyne.TextWrapWord
			items = append(items, widget.NewFormItem(k.keys, l))
		}
		return widget.NewForm(items...)
	}
	rt := widget.NewRichText(helpSegments(t.text)...)
	rt.Wrapping = fyne.TextWrapWord
	return rt
}

// helpSection is a section's name in a topic: bold, on its own line.
var helpSection = widget.RichTextStyle{ColorName: theme.ColorNameForeground, SizeName: theme.SizeNameText,
	TextStyle: fyne.TextStyle{Bold: true}}

// helpSegments lays a topic's text out: a line each, paragraphs apart, and
// a section's name ("Arranging Home": short, with no stop, and points
// under it) in bold.
func helpSegments(text string) []widget.RichTextSegment {
	lines := strings.Split(text, "\n")
	var segs []widget.RichTextSegment
	for i, line := range lines {
		style := widget.RichTextStyleParagraph
		if isHelpSection(line, i+1 < len(lines) && strings.HasPrefix(lines[i+1], "• ")) {
			style = helpSection
		}
		segs = append(segs, &widget.TextSegment{Text: line, Style: style})
	}
	return segs
}

// isHelpSection reports whether line names a section: it is short, ends
// without a stop or colon, and the points of the section follow it.
func isHelpSection(line string, pointsNext bool) bool {
	if !pointsNext || line == "" || strings.HasPrefix(line, "• ") || len([]rune(line)) > 48 {
		return false
	}
	return !strings.ContainsAny(line[len(line)-1:], ".:!?)")
}

// showHelp opens topic k's instructions in a dialog; All instructions goes
// on to Settings → Instructions, there.
func (u *UI) showHelp(k string) {
	t := helpFor(k)
	wide := canvas.NewRectangle(color.Transparent)
	wide.SetMinSize(fyne.NewSize(520, 0))
	newModal(t.title, "All instructions", "Close", container.NewStack(wide, helpBody(t)), func(ok bool) {
		if ok {
			u.showInstructionsAt(k)
		}
	}, u.w).Show()
}

// showInstructionsAt opens Settings → Instructions at topic k.
func (u *UI) showInstructionsAt(k string) {
	u.showInstructions()
	if u.current != pageSettings {
		return
	}
	u.filterInstructions("")
	if it := u.instr.items[k]; it != nil {
		it.Open = true
		u.instr.acc.Refresh()
		u.revealSetting(tabInstructions, u.instr.acc)
	}
}

// helpButton is a page header's ?: its instructions.
func (u *UI) helpButton(k string) fyne.CanvasObject {
	return newTipButton(u.tips, theme.QuestionIcon(), "Help for this page (F1)", func() { u.showHelp(k) })
}

// whatsThis is a link to topic k's instructions.
func (u *UI) whatsThis(k string) *kbButton {
	b := newButtonWithIcon("What's this?", theme.QuestionIcon(), func() { u.showHelp(k) })
	b.Importance = widget.LowImportance
	return b
}

// appearanceHelp is help text on Settings → Appearance (see helpText).
func (u *UI) appearanceHelp(text string) fyne.CanvasObject { return helpText(text) }

// helpText is an explanation beside what it explains (in Settings and
// Block lists), shown whole: no More… to open, so it's there to read.
func helpText(text string) fyne.CanvasObject {
	l := widget.NewLabel(text)
	l.Wrapping = fyne.TextWrapWord
	l.Importance = widget.LowImportance
	return l
}
