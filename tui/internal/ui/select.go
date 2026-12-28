package ui

import (
	"strconv"
	"strings"

	"github.com/EzeVillo/git-review-workflow/tui/internal/domain"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// SelectItem is one option a SelectOverlay offers.
type SelectItem struct {
	Label string
	// Detail: an optional second line drawn under the label — the start
	// assistant's finish-destination step uses it to spell out what each
	// choice actually does (contracts/cli-invocation.md's own QuickPick
	// mirror in the other three clients).
	Detail string
	Value  string
}

// selectResult is what answering one SelectOverlay question leads to:
// either another question (multi-step flows), a typed config probe, an
// ordinary delegated Cmd, or the finished mutationRequest once the LAST
// question has been answered. At most one outcome is ever set.
type selectResult struct {
	commentForm *CommentsForm
	next        *SelectOverlay
	// probe is reserved for the Start assistant's config reads. Ordinary
	// commands (editor/diff delegation) must stay in cmd because their
	// Bubble Tea messages have a different type and lifecycle.
	probe         tea.Cmd
	probeProgress string
	cmd           tea.Cmd
	done          *mutationRequest
	expected      *domain.StateToken
	// status: set the status line directly and close the picker, with no
	// mutation and nothing further to run.
	status string
	// nextPrompt / confirmNext: the two OTHER overlay kinds a chain can step
	// into — compareReview's own free-text lower/upper questions (T089) are
	// the only user of nextPrompt, and its own confirms:true gate (canonical)
	// is the only user of confirmNext: the LAST step of that chain opens the
	// SAME ConfirmMutation gate the body would, never runs the mutation
	// directly the way startReview's own chain (done) does.
	nextPrompt  *TextPrompt
	confirmNext *ConfirmOverlay
}

// applySelectResult is the ONE place a selectResult (from either a
// SelectOverlay.OnPick or a TextPrompt.OnSubmit — the two step kinds a
// picker chain can produce) resolves into the next Model state: at most one
// of next/nextPrompt/confirmNext ever ends up open, done runs a mutation
// with no confirmation (startReview's own shape), and cmd is whatever must
// run before the NEXT question can even be built (a fresh config probe).
func (m Model) applySelectResult(r selectResult) (Model, tea.Cmd) {
	if r.commentForm != nil {
		m.commentsForm = r.commentForm
		return m, r.commentForm.focus()
	}
	m.selectOverlay = r.next
	m.textPrompt = r.nextPrompt
	m.confirm = r.confirmNext
	if r.status != "" {
		m.statusLine = r.status
	}
	if r.done != nil {
		token := currentStateToken(m.Panel)
		if r.expected != nil {
			token = *r.expected
		}
		return m.beginMutation(*r.done, token)
	}
	if r.probe != nil {
		next, cmd := m.beginAssistantProbe(r.probe)
		if r.probeProgress != "" {
			next.progressOverlay.Text = r.probeProgress
		}
		return next, cmd
	}
	return m, r.cmd
}

// SelectOverlay is a MULTI-STEP, NON-CONFIRMING chooser (tasks.md T069:
// "una serie de pantallas/overlays de SELECCIÓN, no de confirmación"). It
// backs the start assistant's four questions (assistant.go) and the
// setBase/setRemote/finish-destination pickers — every one of them "which
// one of these", never "yes or no".
//
// It is deliberately NOT domain.ConfirmChoice-shaped and never constructs a
// ConfirmOverlay: contracts/tui-surface.md says it outright — "esta lista
// no confirma: elige". Folding a picker into the confirmation gate would
// need a genuine yes/no question, which choosing among options is not.
// Gate 2/3 (scripts/check-client-product-surface.mjs) are scoped to
// ConfirmMutation/ConfirmOverlay by name, so this type sits outside their
// sweep by construction, not by exemption — and none of startReview/
// startFromDraft/setBase/setRemote/finishReview (the ids every picker here
// ultimately runs) are confirms: true in the canonical, so none of these
// flows is SUPPOSED to end at a confirmation at all.
type SelectOverlay struct {
	Title  string
	Notice string
	Items  []SelectItem
	// Cursor is a position in visible(), which is Items unless a filter is on.
	Cursor int
	scroll bool
	// Filter: set on the pickers whose list can be as long as the review. It
	// takes the letters, so j/k/q stop being commands while one is open.
	// countCopy / noMatch are the canonical's file_filter: copy, only set
	// where the list is a list of files.
	Filter    *textinput.Model
	countCopy string
	noMatch   string
	// OnPick is called with the CHOSEN item's Value once Enter picks it.
	OnPick   func(value string) selectResult
	onCancel tea.Cmd
}

// newSelectFilter is the box a filterable picker draws above its rows.
func newSelectFilter(placeholder string) *textinput.Model {
	ti := textinput.New()
	ti.Placeholder = placeholder
	ti.Prompt = "> "
	ti.Focus()
	return &ti
}

// query is what the reviewer typed, or "" with no filter at all.
func (o *SelectOverlay) query() string {
	if o.Filter == nil {
		return ""
	}
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(o.Filter.Value()), `\`, "/"))
}

// visible narrows Items to the ones whose label contains the query, anywhere
// and ignoring case — the same plain match ActionList does.
func (o *SelectOverlay) visible() []SelectItem {
	q := o.query()
	if q == "" {
		return o.Items
	}
	var out []SelectItem
	for _, it := range o.Items {
		if strings.Contains(strings.ToLower(it.Label), q) {
			out = append(out, it)
		}
	}
	return out
}

// HandleMsg resolves one keypress. Without a filter it is HandleKey; with one,
// only the arrows, Enter and Esc are commands and everything else is typed.
// Esc empties the filter first and closes the picker when it is already empty.
func (o *SelectOverlay) HandleMsg(msg tea.KeyMsg) (value string, picked bool, cancelled bool, cmd tea.Cmd) {
	key := msg.String()
	if o.Filter == nil {
		value, picked, cancelled = o.HandleKey(key)
		return value, picked, cancelled, nil
	}
	switch key {
	case "up", "down", "enter", "ctrl+c":
		value, picked, cancelled = o.HandleKey(key)
		return value, picked, cancelled, nil
	case "ctrl+n":
		o.HandleKey("down")
		return "", false, false, nil
	case "ctrl+p":
		o.HandleKey("up")
		return "", false, false, nil
	case "esc":
		if o.Filter.Value() == "" {
			return "", false, true, nil
		}
		o.Filter.SetValue("")
		o.Cursor = 0
		return "", false, false, nil
	}
	before := o.Filter.Value()
	next, cmd := o.Filter.Update(msg)
	o.Filter = &next
	if next.Value() != before {
		// The list just changed: a cursor left from the longer one would point
		// at another row.
		o.Cursor = 0
	}
	return "", false, false, cmd
}

// HandleKey resolves one keypress against the open picker. picked=true
// means Enter chose the item at Cursor; cancelled=true means the whole flow
// was abandoned (Esc/q/ctrl+c) — same "closing it is the same as
// cancelling" shape ConfirmOverlay uses.
func (o *SelectOverlay) HandleKey(key string) (value string, picked bool, cancelled bool) {
	items := o.visible()
	switch key {
	case "j", "down":
		if len(items) > 0 {
			o.Cursor = (o.Cursor + 1) % len(items)
		}
	case "k", "up":
		if len(items) > 0 {
			o.Cursor = (o.Cursor - 1 + len(items)) % len(items)
		}
	case "enter":
		if len(items) > 0 {
			return items[o.Cursor].Value, true, false
		}
	case "esc", "ctrl+c", "q":
		return "", false, true
	}
	return "", false, false
}

// Render draws the picker as the whole frame while it is open — the same
// full-replacement simplification ConfirmOverlay.Render documents, for the
// same ANSI-safety reason.
func (o *SelectOverlay) Render(vp Viewport) string {
	st := stylesFor(vp.Color)
	var lines []string
	lines = append(lines, st.heading.Render(o.Title), "")
	if o.Notice != "" {
		lines = append(lines, st.note.Render(o.Notice), "")
	}
	items, first := o.visible(), 0
	if o.Filter != nil {
		lines = append(lines, o.Filter.View())
		if o.query() != "" && o.countCopy != "" && len(items) > 0 {
			lines = append(lines, st.note.Render(interpolate(o.countCopy,
				"{shown}", strconv.Itoa(len(items)), "{total}", strconv.Itoa(len(o.Items)))))
		}
		lines = append(lines, "")
	}
	if len(items) == 0 {
		empty := "(nothing to choose from)"
		if o.query() != "" {
			empty = "Nothing matches."
			if o.noMatch != "" {
				empty = o.noMatch
			}
		}
		lines = append(lines, st.note.Render(empty))
	}
	if o.scroll && vp.Rows > 0 && len(items) > 0 {
		visible := vp.Rows - len(lines) - 2
		if visible < 1 {
			visible = 1
		}
		if o.Cursor >= visible {
			first = o.Cursor - visible + 1
		}
		end := first + visible
		if end > len(items) {
			end = len(items)
		}
		items = items[first:end]
	}
	for index, it := range items {
		i := index + first
		prefix := "  "
		style := st.secondary
		if i == o.Cursor {
			prefix = "> "
			style = st.primary
		}
		lines = append(lines, prefix+style.Render(it.Label))
		if it.Detail != "" {
			lines = append(lines, "    "+st.note.Render(it.Detail))
		}
	}
	move, leave := "j/k", ":cancel"
	if o.Filter != nil {
		move = "up/down"
		if o.Filter.Value() != "" {
			leave = ":clear"
		}
	}
	lines = append(lines, "", st.keybar.Render(move)+":move  "+st.keybar.Render("enter")+":pick  "+st.keybar.Render("esc")+leave)
	if vp.Cols > 0 {
		var wrapped []string
		for _, l := range lines {
			wrapped = append(wrapped, wrapLine(l, vp.Cols)...)
		}
		lines = wrapped
	}
	if vp.Rows > 0 && len(lines) > vp.Rows {
		lines = lines[:vp.Rows]
	}
	return strings.Join(lines, "\n")
}
