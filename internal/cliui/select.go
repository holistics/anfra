package cliui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Choice is a row of a Select: its text, a muted note after it, and what
// choosing it answers.
type Choice struct{ Label, Note, Value string }

// SelectOptions are what Select shows. Its rows are the Choices, then Other,
// then Skip.
type SelectOptions struct {
	Title    string // the first line a heading, later lines muted
	Choices  []Choice
	Selected int // the row the cursor starts on
	// Other is the label of a row that opens a text entry, "" for none. With no
	// Choices, a cursor starting on it opens the entry at once.
	Other     string
	OtherText string // the entry's starting text
	// Check is the problem with a typed answer, shown under the entry, "" when
	// there's none. Nil accepts any text. An empty entry is never accepted.
	Check func(string) string
	Skip  string // the label of a last row that answers nothing, "" for none
}

// ChecklistRow is a row of a Checklist: its text, a muted note after it, and
// whether it starts ticked.
type ChecklistRow struct {
	Label, Note string
	Ticked      bool
}

// maxListRows is how many rows a list shows at once, on a terminal tall enough.
const maxListRows = 12

type listRow struct {
	label, note string
	box         string // a checklist's tick box, "" for a select's row
}

func (r listRow) FilterValue() string { return r.label }

// listRowDelegate draws each row on one line, cut short to fit.
type listRowDelegate struct{ styles TerminalStyles }

func (d listRowDelegate) Height() int                         { return 1 }
func (d listRowDelegate) Spacing() int                        { return 0 }
func (d listRowDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }
func (d listRowDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	r := item.(listRow)
	marker, label := "  ", r.label
	if index == m.Index() {
		marker, label = d.styles.Accent.Render("> "), d.styles.Selection.Render(label)
	}
	line := marker + r.box + label
	if r.note != "" {
		line += "  " + d.styles.Muted.Render(r.note)
	}
	_, _ = io.WriteString(w, ansi.Truncate(line, max(1, m.Width()), "…"))
}

// listPrompt is what a Select and a Checklist share: a title over a list of
// rows the cursor moves in.
type listPrompt struct {
	rows          list.Model
	title         []string
	width, height int
	finished      bool // the program is ending, so it leaves nothing on screen
	confirmed     bool // it ended with an answer, not canceled
	problem       string
	styles        TerminalStyles
}

func newListPrompt(out io.Writer, title string, rows []list.Item) listPrompt {
	styles := NewTerminalStyles(out)
	l := list.New(rows, listRowDelegate{styles: styles}, 80, maxListRows)
	l.SetFilteringEnabled(false)
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetShowHelp(false)
	l.SetShowPagination(false)
	l.DisableQuitKeybindings()
	l.KeyMap = list.KeyMap{CursorUp: key.NewBinding(key.WithKeys("up")), CursorDown: key.NewBinding(key.WithKeys("down"))}
	lines := strings.Split(title, "\n")
	for i := range lines {
		lines[i] = SafeText(lines[i])
	}
	p := listPrompt{rows: l, title: lines, width: 80, height: 24, styles: styles}
	p.resize()
	return p
}

// heading is the title, its first line a heading and the rest muted.
func (p *listPrompt) heading() string {
	width := max(1, p.width)
	heading := p.styles.Heading.Render(ansi.Wrap(p.title[0], width, ""))
	for _, line := range p.title[1:] {
		heading += "\n" + p.styles.Muted.Render(ansi.Wrap(line, width, ""))
	}
	return heading
}

func (p *listPrompt) resize() {
	// Beside the title and the rows: a blank line, the problem, the position
	// and the key help.
	room := p.height - lipgloss.Height(p.heading()) - 4
	p.rows.SetSize(max(1, p.width), max(1, min(len(p.rows.Items()), maxListRows, room)))
}

// view is the title, then body, then what's wrong and the keys that work.
func (p *listPrompt) view(body, keys string) tea.View {
	if p.finished {
		return tea.NewView("")
	}
	view := p.heading() + "\n\n" + body
	if p.problem != "" {
		view += "\n" + p.styles.Error.Render(p.problem)
	}
	view += "\n" + p.styles.Muted.Render(keys)
	return tea.NewView(ansi.Wrap(view, max(1, p.width), ""))
}

// listView is the rows, and where the cursor is among them when they don't all
// fit.
func (p *listPrompt) listView() string {
	view := p.rows.View()
	if p.rows.Paginator.TotalPages > 1 {
		view += "\n" + p.styles.Muted.Render(fmt.Sprintf("Row %d of %d", p.rows.Index()+1, len(p.rows.Items())))
	}
	return view
}

func (p *listPrompt) finish(confirmed bool) tea.Cmd {
	p.finished, p.confirmed = true, confirmed
	return tea.Quit
}

// runListPrompt runs m, whose prompt is p, until it's answered. A canceled one
// is context.Canceled.
func runListPrompt(ctx context.Context, in io.Reader, out io.Writer, m tea.Model, p *listPrompt) error {
	opts, finishOutput := terminalOptions(in, out)
	opts = append(opts, tea.WithContext(ctx))
	_, err := tea.NewProgram(m, opts...).Run()
	err = errors.Join(err, finishOutput())
	switch {
	case err != nil && ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return err
	case !p.confirmed:
		return context.Canceled
	}
	return nil
}

type selectPrompt struct {
	listPrompt
	opts    SelectOptions
	input   textinput.Model
	editing bool
	value   string
	skipped bool
}

// Select asks for one answer: a choice the cursor picks, or text typed at the
// Other row. It returns the value chosen or typed, or skipped true for the Skip
// row. Esc on the entry goes back to the rows. Esc on the rows, Ctrl-C, or Esc
// on an entry that is the only row, returns context.Canceled. Callers own
// interaction policy and pass stderr as out.
func Select(ctx context.Context, in io.Reader, out io.Writer, opts SelectOptions) (value string, skipped bool, err error) {
	var rows []list.Item
	for _, c := range opts.Choices {
		rows = append(rows, listRow{label: SafeText(c.Label), note: SafeText(c.Note)})
	}
	for _, label := range []string{opts.Other, opts.Skip} {
		if label != "" {
			rows = append(rows, listRow{label: SafeText(label)})
		}
	}
	if len(rows) == 0 {
		return "", false, errors.New("select: no rows")
	}
	m := &selectPrompt{listPrompt: newListPrompt(out, opts.Title, rows), opts: opts}
	m.rows.Select(min(max(opts.Selected, 0), len(rows)-1))
	m.input = textinput.New()
	m.input.CharLimit = 4096
	inputStyles := textinput.StyleState{Prompt: m.styles.Accent, Placeholder: m.styles.Muted, Suggestion: m.styles.Muted}
	m.input.SetStyles(textinput.Styles{Focused: inputStyles, Blurred: inputStyles})
	m.input.SetValue(SafeText(opts.OtherText))
	m.input.SetWidth(m.width - 4)
	m.editing = len(opts.Choices) == 0 && m.onOther()
	if err := runListPrompt(ctx, in, out, m, &m.listPrompt); err != nil {
		return "", false, err
	}
	return m.value, m.skipped, nil
}

// onOther is whether the cursor is on the Other row.
func (m *selectPrompt) onOther() bool {
	return m.opts.Other != "" && m.rows.Index() == len(m.opts.Choices)
}

func (m *selectPrompt) Init() tea.Cmd {
	if m.editing {
		return m.input.Focus()
	}
	return nil
}

func (m *selectPrompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		m.input.SetWidth(max(1, m.width-4))
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, m.finish(false)
		case "esc":
			if m.editing && len(m.rows.Items()) > 1 {
				m.editing, m.problem = false, ""
				m.input.Blur()
				return m, nil
			}
			return m, m.finish(false)
		case "enter":
			return m, m.enter()
		}
	}
	var cmd tea.Cmd
	if m.editing {
		m.input, cmd = m.input.Update(msg)
	} else {
		m.rows, cmd = m.rows.Update(msg)
	}
	return m, cmd
}

// enter answers with the row or the entry, or opens the entry.
func (m *selectPrompt) enter() tea.Cmd {
	switch {
	case m.editing:
		typed := strings.TrimSpace(m.input.Value())
		if typed == "" {
			m.problem = "Type an answer first."
			return nil
		}
		if m.opts.Check != nil {
			if m.problem = m.opts.Check(typed); m.problem != "" {
				return nil
			}
		}
		m.value = typed
	case m.onOther():
		m.editing = true
		return m.input.Focus()
	case m.rows.Index() < len(m.opts.Choices):
		m.value = m.opts.Choices[m.rows.Index()].Value
	default:
		m.skipped = true
	}
	return m.finish(true)
}

func (m *selectPrompt) View() tea.View {
	if !m.editing {
		return m.view(m.listView(), "Up/down: move  Enter: select  Esc: cancel")
	}
	keys := "Enter: confirm  Esc: back  Ctrl-C: cancel"
	if len(m.rows.Items()) == 1 {
		keys = "Enter: confirm  Esc: cancel"
	}
	return m.view(m.input.View(), keys)
}

type checklistPrompt struct {
	listPrompt
	ticked []bool
	check  func([]bool) string
}

// Checklist asks which rows to tick, and returns each row's ticked state. Space
// ticks or unticks the row under the cursor, a ticks or unticks them all, and
// Enter confirms, unless check, if set, returns a problem, which is shown
// instead. Esc or Ctrl-C returns context.Canceled. Callers own interaction
// policy and pass stderr as out.
func Checklist(ctx context.Context, in io.Reader, out io.Writer, title string, rows []ChecklistRow, check func(ticked []bool) string) ([]bool, error) {
	if len(rows) == 0 {
		return nil, errors.New("checklist: no rows")
	}
	items := make([]list.Item, len(rows))
	ticked := make([]bool, len(rows))
	for i, r := range rows {
		items[i] = listRow{label: SafeText(r.Label), note: SafeText(r.Note), box: tickBox(r.Ticked)}
		ticked[i] = r.Ticked
	}
	m := &checklistPrompt{listPrompt: newListPrompt(out, title, items), ticked: ticked, check: check}
	if err := runListPrompt(ctx, in, out, m, &m.listPrompt); err != nil {
		return nil, err
	}
	return m.ticked, nil
}

func tickBox(ticked bool) string {
	if ticked {
		return "[x] "
	}
	return "[ ] "
}

func (m *checklistPrompt) tick(i int, ticked bool) {
	m.ticked[i] = ticked
	r := m.rows.Items()[i].(listRow)
	r.box = tickBox(ticked)
	m.rows.SetItem(i, r)
}

func (m *checklistPrompt) Init() tea.Cmd { return nil }

func (m *checklistPrompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			return m, m.finish(false)
		case "space":
			i := m.rows.Index()
			m.tick(i, !m.ticked[i])
			m.problem = ""
			return m, nil
		case "a":
			all := slices.Contains(m.ticked, false)
			for i := range m.ticked {
				m.tick(i, all)
			}
			m.problem = ""
			return m, nil
		case "enter":
			if m.check != nil {
				if m.problem = m.check(slices.Clone(m.ticked)); m.problem != "" {
					return m, nil
				}
			}
			return m, m.finish(true)
		}
	}
	var cmd tea.Cmd
	m.rows, cmd = m.rows.Update(msg)
	return m, cmd
}

func (m *checklistPrompt) View() tea.View {
	return m.view(m.listView(), "Up/down: move  Space: tick  a: all or none  Enter: confirm  Esc: cancel")
}
