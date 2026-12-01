package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vvanouytsel/calamares/internal/gh"
)

// pullsView lists pull requests: the open ones that concern you (the Pull
// requests tab), or the open ones of one repo (a tab of the repo screen).
type pullsView struct {
	id   int
	repo string // "" for your own list
	t    *Table
	// A repo's list is kept here; your own list lives in the store.
	prs []gh.PullRequest
	loadState
	// view is the view of your own list on display, with a table each, so a
	// view keeps its filter and ticks while you look at another.
	view   int
	tables []*Table
}

// pullViews are the views of your own list: the pull requests you opened,
// the ones that ask for your review, and the others you take part in.
var pullViews = []string{"Created", "To review", "Involved"}

const (
	pullsCreated = iota
	pullsToReview
	pullsInvolved
)

// pullViewWhy is why a pull request is in each view of your own list.
var pullViewWhy = []string{gh.WhyYours, gh.WhyReview, gh.WhyInvolved}

// pullsLiveEvery is how often a list of pull requests refreshes while live.
const pullsLiveEvery = time.Minute

type repoPullsMsg struct {
	id  int
	prs []gh.PullRequest
	err error
}

func (m repoPullsMsg) viewID() int { return m.id }

func newPullsView(a *App, repo string) *pullsView {
	v := &pullsView{id: a.newID(), repo: repo}
	if repo != "" {
		v.t = newPullsTable(false, true)
		var prs []gh.PullRequest
		if at, ok := a.client.Recall(v.snapshot(), &prs); ok {
			v.prs, v.at = prs, at
		}
		return v
	}
	for i := range pullViews {
		// What you created is yours, so its author column stays hidden; author: still filters.
		v.tables = append(v.tables, newPullsTable(true, i != pullsCreated))
	}
	v.t = v.tables[pullsCreated]
	return v
}

// newPullsTable is a table of pull requests: with their repo for your own
// list, or with their branch for the list of one repo.
func newPullsTable(ownList, showAuthor bool) *Table {
	var cols []Column
	if ownList {
		cols = append(cols, Column{Title: "REPO", Max: 30, Flex: true, MidCut: true, Help: "the repository"})
	}
	cols = append(cols,
		Column{Title: "#", Right: true, Help: "its number"},
		Column{Title: "TITLE", Max: 60, Flex: true, Below: true},
		Column{Title: "AUTHOR", Max: 20, Flex: true, Drop: 2, Hidden: !showAuthor, Help: "who opened it"},
	)
	if !ownList {
		cols = append(cols, Column{Title: "BRANCH", Max: 30, Flex: true, Drop: 1, Help: "the branch it would merge"})
	}
	cols = append(cols,
		Column{Title: "CHECKS", Help: "how its checks did: how many passed of all, or how many fail"},
		Column{Title: "REVIEW", Help: "where the review stands: needs review, approved, changes requested or draft"},
		Column{Title: "UPDATED", Right: true, Min: 3, Help: "how long ago it last changed"},
	)
	t := newTable(cols...)
	t.Tickable = true
	t.Empty = "Loading pull requests…"
	return t
}

func (v *pullsView) snapshot() string { return repoPullsSnapshot(v.repo) }

// repoPullsSnapshot is the name a repo's list of open pull requests is kept under.
func repoPullsSnapshot(repo string) string { return "pulls:" + repo }

func (v *pullsView) ID() int { return v.id }
func (v *pullsView) Crumb() string {
	if v.repo != "" {
		return "pull requests"
	}
	return "Pull requests"
}
func (v *pullsView) Init(a *App) tea.Cmd { return nil }

func (v *pullsView) list(a *App) []gh.PullRequest {
	if v.repo != "" {
		return v.prs
	}
	var out []gh.PullRequest
	for _, pr := range a.st.prs {
		if pr.Why == pullViewWhy[v.view] {
			out = append(out, pr)
		}
	}
	return out
}

// state is how reading the list went.
func (v *pullsView) state(a *App) *loadState {
	if v.repo != "" {
		return &v.loadState
	}
	return &a.st.prsState
}

func (v *pullsView) Updated(a *App) time.Time { return v.state(a).at }

func (v *pullsView) Loading(a *App) bool { return v.state(a).busy }

// Refresh reads the list again: when asked, or every minute while live.
func (v *pullsView) Refresh(a *App, force bool) tea.Cmd {
	if !force && !v.state(a).waited(pullsLiveEvery) {
		return nil
	}
	if v.repo == "" {
		return a.st.loadPRs(a)
	}
	if !v.begin() {
		return nil
	}
	id, repo, key := v.id, v.repo, v.snapshot()
	return func() tea.Msg {
		prs, err := a.client.RepoPullRequests(context.Background(), repo)
		if err == nil {
			a.client.Remember(key, prs)
		}
		return repoPullsMsg{id, prs, err}
	}
}

func (v *pullsView) Update(a *App, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case repoPullsMsg:
		v.end(msg.err)
		if msg.err != nil {
			return a.flashCmd(nError, "Could not read the pull requests of "+v.repo+": "+msg.err.Error())
		}
		v.prs = msg.prs
		return nil
	case tea.KeyMsg:
		return v.key(a, msg.String())
	}
	return nil
}

func (v *pullsView) selected(a *App) (gh.PullRequest, bool) {
	r := v.t.Selected()
	if r == nil {
		return gh.PullRequest{}, false
	}
	for _, pr := range v.list(a) {
		if prKey(pr) == r.Key {
			return pr, true
		}
	}
	return gh.PullRequest{}, false
}

func prKey(pr gh.PullRequest) string { return fmt.Sprintf("%s#%d", pr.Repo, pr.Number) }

func (v *pullsView) key(a *App, k string) tea.Cmd {
	cmd, _ := a.press(v.Keys(a), k)
	return cmd
}

// ClearMarks unticks the ticked pull requests (esc does it before it goes back).
func (v *pullsView) ClearMarks() bool { return v.t.ClearMarks() }

// marked lists the ticked pull requests.
func (v *pullsView) marked(a *App) []gh.PullRequest {
	var out []gh.PullRequest
	for _, pr := range v.list(a) {
		if v.t.Marked(prKey(pr)) {
			out = append(out, pr)
		}
	}
	return out
}

// tickKeys tick pull requests, so a, C and M act on all of them.
func (v *pullsView) tickKeys() []Binding {
	return []Binding{
		{Keys: []string{" "}, Label: "space", Desc: "select", Help: "select the pull request: then A, C and M act on all selected ones",
			Do: do(func() tea.Cmd { v.t.ToggleMark(); return nil })},
		v.t.rangeKeys(),
		{Keys: []string{"ctrl+a"}, Help: "select every pull request shown (again: unselect them)", Do: do(func() tea.Cmd { v.t.MarkAll(); return nil })},
	}
}

// bulkKeys approve, request changes on or merge every selected pull request.
func (v *pullsView) bulkKeys(a *App, prs []gh.PullRequest) []Binding {
	n := len(prs)
	about := []string{sWhite.Render(fmt.Sprintf("%d pull requests", n))}
	for i, pr := range prs {
		if i == 6 {
			about = append(about, sDim.Render(fmt.Sprintf("… and %d more", n-i)))
			break
		}
		about = append(about, sDim.Render(fmt.Sprintf("%s #%d · ", a.short(pr.Repo), pr.Number))+sText.Render(pr.Title))
	}
	return []Binding{
		{Keys: []string{"A"}, Desc: fmt.Sprintf("approve (%d)", n), Help: "approve every selected pull request", Mutates: true, Need: gh.CapComment,
			Do: do(func() tea.Cmd {
				return confirm(fmt.Sprintf("Approve %d pull requests?", n), append(about, "", "An approving review is submitted on each."), "Approve", false, func() tea.Cmd {
					return v.bulk(a, prs, "Approved", func(ctx context.Context, pr gh.PullRequest) error {
						return a.client.ReviewPullRequest(ctx, pr.Repo, pr.Number, "APPROVE", "")
					}, func(n int) {
						a.earnReview("APPROVE", n)
						a.earnBest("bulk-approver", n)
					})
				})
			})},
		{Keys: []string{"C"}, Desc: fmt.Sprintf("request changes (%d)", n), Help: "request changes on every selected pull request", Mutates: true, Need: gh.CapComment,
			Do: do(func() tea.Cmd {
				return askEditor("Request changes", about, "what needs to change, the same for each", "", "submits a review on each", true, func(text string) tea.Cmd {
					return v.bulk(a, prs, "Requested changes on", func(ctx context.Context, pr gh.PullRequest) error {
						return a.client.ReviewPullRequest(ctx, pr.Repo, pr.Number, "REQUEST_CHANGES", text)
					}, func(n int) { a.earnReview("REQUEST_CHANGES", n) })
				})
			})},
		{Keys: []string{"M"}, Desc: fmt.Sprintf("merge (%d)", n), Help: "merge every selected pull request, the same way", Mutates: true, Need: gh.CapWrite,
			Do: do(func() tea.Cmd { return v.bulkMerge(a, prs, about) })},
	}
}

// bulkMerge asks how to merge, then to confirm, then merges each in turn;
// GitHub refuses the ones its repo doesn't allow that way or can't merge.
func (v *pullsView) bulkMerge(a *App, prs []gh.PullRequest, about []string) tea.Cmd {
	var items []pickItem
	for _, m := range []string{"squash", "merge", "rebase"} {
		items = append(items, pickItem{value: m, label: m, note: sDim.Render(mergeMethodNote[m])})
	}
	return openModal(newPicker("merge-many", fmt.Sprintf("Merge %d pull requests", len(prs)), "", items, func(method string) tea.Cmd {
		lines := append(slices.Clone(about), "", "Each is merged into its base with "+method+"; one GitHub refuses is left as it is.")
		return confirm(fmt.Sprintf("Merge %d pull requests?", len(prs)), lines, "Merge", true, func() tea.Cmd {
			return v.bulk(a, prs, "Merged", func(ctx context.Context, pr gh.PullRequest) error {
				return a.client.MergePullRequest(ctx, pr.Repo, pr.Number, method)
			}, func(n int) {
				for range n {
					a.earnMerge(time.Now(), nil)
				}
			})
		})
	}))
}

// bulk does fn to each pull request and says how many it did; the ticks go.
func (v *pullsView) bulk(a *App, prs []gh.PullRequest, done string, fn func(ctx context.Context, pr gh.PullRequest) error, earned func(n int)) tea.Cmd {
	if a.opts.ReadOnly {
		return a.flashCmd(nHint, readOnlyText)
	}
	v.t.ClearMarks()
	id := v.id
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var failed []string
		for _, pr := range prs {
			if err := fn(ctx, pr); err != nil {
				failed = append(failed, fmt.Sprintf("%s #%d: %v", a.short(pr.Repo), pr.Number, err))
			}
		}
		text := fmt.Sprintf("%s %d of %d pull requests", done, len(prs)-len(failed), len(prs))
		if len(failed) > 0 {
			return actionMsg{viewID: id, err: fmt.Errorf("%s · %s", text, strings.Join(failed, " · "))}
		}
		ok := len(prs) - len(failed)
		return actionMsg{viewID: id, text: text, then: func() tea.Cmd { earned(ok); return nil }}
	}
}

func (v *pullsView) Keys(a *App) []Binding {
	var pre []Binding
	if prs := v.marked(a); len(prs) > 0 {
		pre = v.bulkKeys(a, prs)
	}
	pr, ok := v.selected(a)
	if !ok {
		return grouped("PULL REQUESTS", v.newKeys(a, append(append(append(pre, v.tickKeys()...), v.viewKeys(a)...), filterHint, a.twoLineKey(), v.t.moveKeys())...)...)
	}
	bs := append(pre, Binding{Keys: []string{"enter", "right"}, Label: "enter", Desc: "open", Do: do(func() tea.Cmd { return a.push(newPRView(a, pr.Repo, pr.Number)) })})
	bs = append(bs, a.prKeys(pr.Repo, pr.Number, pr.Title)...)
	bs = append(bs, a.prAsideBinding(pr), a.personKey(pr.Author))
	bs = append(bs, Binding{Keys: []string{"o"}, Desc: "open in browser", Help: "open in the browser", Do: do(func() tea.Cmd { return a.openURL(pr.URL) })})
	bs = append(bs, v.tickKeys()...)
	bs = append(bs, v.viewKeys(a)...)
	bs = append(bs,
		filterHint,
		a.twoLineKey(),
		Binding{Keys: []string{"y"}, Desc: "copy link", Help: "copy the link", Do: do(func() tea.Cmd { return a.copyText(pr.URL, "pull request URL") })},
		v.t.moveKeys(),
	)
	return grouped("PULL REQUESTS", v.newKeys(a, bs...)...)
}

// viewKeys switch between the views of your own list.
func (v *pullsView) viewKeys(a *App) []Binding {
	if v.repo != "" {
		return nil
	}
	return []Binding{viewKeys("next view", "next view", "PULL REQUESTS", func(d int) tea.Cmd {
		v.view = (v.view + d + len(pullViews)) % len(pullViews)
		v.t = v.tables[v.view]
		v.rebuild(a)
		return nil
	})}
}

func (v *pullsView) rebuild(a *App) {
	now := time.Now()
	var rows []Row
	for _, pr := range v.list(a) {
		aside := v.view == pullsToReview && a.prAside(pr)
		title, review := sWhite.Render(pr.Title), reviewCell(pr)
		if aside {
			title, review = sDim.Render(pr.Title), Cell{Text: "set aside", Styled: sDim.Render("set aside")}
		}
		cells := []Cell{}
		if v.repo == "" {
			cells = append(cells, iconText("repo", a.short(pr.Repo), false))
		}
		num := fmt.Sprintf("#%d", pr.Number)
		cells = append(cells,
			Cell{Text: num, Styled: sGold.Render(num)},
			Cell{Text: icon("pr") + pr.Title, Styled: prIcon("OPEN", pr.Draft) + title},
			iconCell("user", pr.Author, sText, cTeal),
		)
		if v.repo != "" {
			cells = append(cells, iconText("branch", pr.Branch, false))
		}
		cells = append(cells, checksCell(pr.Checks), review, steelCell(age(pr.UpdatedAt, now), false))
		rows = append(rows, Row{Key: prKey(pr), Kind: KOK, Cells: cells})
	}
	v.t.Empty = v.emptyText()
	switch {
	case v.Loading(a) && len(rows) == 0:
		v.t.Empty = "Loading pull requests…"
	case v.loadErr(a) != nil && len(rows) == 0:
		v.t.Empty = "Could not load pull requests: " + v.loadErr(a).Error()
	}
	v.t.SetRows(rows)
}

// emptyText says why the list on display has nothing in it.
func (v *pullsView) emptyText() string {
	switch {
	case v.repo != "":
		return "No open pull requests in this repo."
	case v.view == pullsToReview:
		return "Nothing is waiting for your review."
	case v.view == pullsInvolved:
		return "No open pull requests of others that involve you."
	}
	return "You have no open pull requests."
}

func (v *pullsView) loadErr(a *App) error { return v.state(a).err }

// tintCell is a cell in the colour of a status, crisp: no block behind it.
func tintCell(k Kind, text string) Cell {
	return Cell{Text: text, Styled: fg(k.Color()).Render(text)}
}

// checksCell summarises a PR's checks as a chip: "✓ 6/6", "✗ 1/7", "◐ 2/7".
func checksCell(c gh.CheckSummary) Cell {
	switch {
	case c.Total == 0:
		return Cell{Text: "– none", Styled: sDim.Render("– none")}
	case c.Failed > 0:
		return tintCell(KFail, fmt.Sprintf("✗ %d of %d failing", c.Failed, c.Total))
	case c.Pending > 0:
		return tintCell(KRun, fmt.Sprintf("◐ %d running", c.Pending))
	}
	return tintCell(KOK, fmt.Sprintf("✓ %d/%d", c.Passed, c.Total))
}

func reviewCell(pr gh.PullRequest) Cell {
	switch {
	case pr.Draft:
		return Cell{Text: "draft", Styled: sDim.Render("draft")}
	case pr.ReviewDecision == "APPROVED":
		return tintCell(KOK, "✓ approved")
	case pr.ReviewDecision == "CHANGES_REQUESTED":
		return tintCell(KFail, "✗ changes requested")
	case pr.ReviewDecision == "REVIEW_REQUIRED":
		return tintCell(KWait, "◆ needs review")
	}
	return Cell{Text: "–", Styled: sDim.Render("–")}
}

func (v *pullsView) SetFilter(a *App, q string) { v.t.SetFilter(q, a.me) }
func (v *pullsView) FilterValue() string        { return v.t.Filter() }
func (v *pullsView) FilterInfo(a *App) filterInfo {
	return v.t.Info()
}

func (v *pullsView) sync(a *App) { v.rebuild(a) }

func (v *pullsView) Render(a *App, w, h int) string {
	v.t.TwoLine = a.twoLine
	head := " " + a.filterLine(v.t.Filter(), v.FilterInfo(a))
	if n := len(v.t.Marks()); n > 0 {
		head = tickedLine(n, w, "a", "approve", "C", "request changes", "M", "merge")
	}
	if v.repo != "" {
		return head + "\n" + v.t.Render(w-2, h-3)
	}
	st := v.stats(a)
	var chips []string
	if st.review > 0 {
		chips = append(chips, statusChip(KWait, 0, fmt.Sprintf("%d to review", st.review)))
	}
	if st.failing > 0 {
		chips = append(chips, statusChip(KFail, 0, fmt.Sprintf("%d failing", st.failing)))
	}
	if st.ready > 0 {
		chips = append(chips, statusChip(KOK, 0, fmt.Sprintf("%d ready to merge", st.ready)))
	}
	if st.drafts > 0 {
		chips = append(chips, sDim.Render(fmt.Sprintf("%d draft", st.drafts)))
	}
	subtitle := []string{"open, created by you", "open, awaiting your review", "open, involving you"}[v.view]
	return listWithPanel(a, w, h,
		[]string{screenTitleMore("pr", "Pull requests", subtitle, v.t.Len(), a.st.prsMore[pullViewWhy[v.view]], chips, w), viewStrip(v.stripItems(a), v.view, w), head},
		func(lw, lh int) string { return v.t.Render(lw, lh) },
		func(pw, ph int) []string { return v.panel(a, pw, ph) })
}

// stripItems are the views of your own list with how many each holds; To
// review is in the waiting colour while one waits for you.
func (v *pullsView) stripItems(a *App) []stripItem {
	items := make([]stripItem, len(pullViews))
	for k, name := range pullViews {
		items[k] = stripItem{Label: name, Icon: []string{"pencil", "eye", "at"}[k]}
		n := 0
		for _, pr := range a.st.prs {
			if pr.Why == pullViewWhy[k] {
				n++
			}
		}
		items[k].Count = countMore(n, a.st.prsMore[pullViewWhy[k]])
	}
	if v.waitingForYou(a) > 0 {
		items[pullsToReview].St = &sWait
	}
	return items
}

// waitingForYou counts your review requests you haven't set aside.
func (v *pullsView) waitingForYou(a *App) int {
	n := 0
	for _, pr := range a.st.prs {
		if a.prWaits(pr) {
			n++
		}
	}
	return n
}

// prKeys are the keys that act on a pull request, shared by every screen
// that shows one. Each asks before it changes anything.
func (a *App) prKeys(repo string, number int, title string) []Binding {
	label := fmt.Sprintf("%s #%d", a.short(repo), number)
	about := []string{sWhite.Render(label) + sDim.Render(" · "+title)}
	if n := len(a.pendingFor(repo, number)); n > 0 {
		about = append(about, sAmber.Render(fmt.Sprintf("with %d pending comments", n)))
	}
	return grouped("A PULL REQUEST",
		Binding{Keys: []string{"A"}, Desc: "approve", Help: "approve the pull request", Mutates: true, Need: gh.CapComment, Repo: repo, Do: do(func() tea.Cmd {
			return confirm("Approve pull request?", append(about, "", "Your approving review will be submitted."), "Approve", false, func() tea.Cmd {
				return a.review(repo, number, "APPROVE", "", "Approved "+label)
			})
		})},
		Binding{Keys: []string{"C"}, Desc: "request changes", Help: "request changes", Mutates: true, Need: gh.CapComment, Repo: repo, Do: do(func() tea.Cmd {
			return askEditor("Request changes", about, "what needs to change", "", "submits the review", true, func(text string) tea.Cmd {
				return a.review(repo, number, "REQUEST_CHANGES", text, "Requested changes on "+label)
			})
		})},
		Binding{Keys: []string{"W"}, Desc: "comment", Help: "write a comment on the pull request", Mutates: true, Need: gh.CapComment, Repo: repo, Do: do(func() tea.Cmd {
			return askEditor("Comment", about, "your comment", "", "posts it", true, func(text string) tea.Cmd {
				if len(a.pendingFor(repo, number)) > 0 {
					return a.review(repo, number, "COMMENT", text, "Reviewed "+label)
				}
				return a.actThen(repo, "Commented on "+label, func(ctx context.Context) error {
					return a.client.CommentOnPullRequest(ctx, repo, number, text)
				}, func() tea.Cmd { a.earnReview("COMMENT", 1); return nil })
			})
		})},
		Binding{Keys: []string{"M"}, Desc: "merge", Help: "merge: pick how (or auto-merge once the checks pass), then confirm", Mutates: true, Need: gh.CapWrite, Repo: repo,
			Do: do(func() tea.Cmd { return a.mergePR(repo, number, title) })},
		a.watchPRKey(repo, number),
	)
}

// mergePR asks how to merge (as far as the repo allows it), then to confirm.
func (a *App) mergePR(repo string, number int, title string) tea.Cmd {
	label := fmt.Sprintf("%s #%d", a.short(repo), number)
	return func() tea.Msg {
		d, err := a.client.PullRequestDetails(context.Background(), repo, number)
		if err != nil {
			return flashMsg{nError, "Could not check the pull request: " + err.Error()}
		}
		if len(d.MergeMethods) == 0 {
			return flashMsg{nHint, "This repo allows no way to merge from here."}
		}
		return modalMsg{newPicker("merge", "Merge "+label, "", mergeItems(d), func(method string) tea.Cmd {
			if method == autoMergeOff || strings.HasPrefix(method, autoMergePrefix) {
				return a.autoMergeChoice(repo, label, d, method)
			}
			lines := []string{sWhite.Render(label) + sDim.Render(" · "+title), sDim.Render(d.Branch + " → " + d.Base)}
			if warn := mergeWarning(d); warn != "" {
				lines = append(lines, "", sAmber.Render(warn))
			}
			lines = append(lines, "", fmt.Sprintf("It will be merged into %s with %s.", d.Base, method))
			return confirm("Merge pull request?", lines, "Merge", true, func() tea.Cmd {
				return a.actThen(repo, "Merged "+label, func(ctx context.Context) error {
					return a.client.MergePullRequest(ctx, repo, number, method)
				}, func() tea.Cmd { a.earnMerge(time.Now(), &d); return nil })
			})
		})}
	}
}

var mergeMethodNote = map[string]string{
	"squash": "one commit on the base branch",
	"merge":  "a merge commit, keeping every commit",
	"rebase": "every commit replayed on the base branch",
}

// mergeWarning explains what GitHub says may stop the merge.
func mergeWarning(d gh.PullRequestDetail) string {
	switch {
	case d.Mergeable == "CONFLICTING" || d.MergeState == "DIRTY":
		return "It has merge conflicts; GitHub will refuse."
	case d.MergeState == "BLOCKED":
		return "Required reviews or checks aren't satisfied; GitHub may refuse."
	case d.MergeState == "BEHIND":
		return "It is behind its base branch; the repo may require updating it first."
	case d.MergeState == "UNSTABLE":
		return "Some checks are failing."
	case d.Draft:
		return "It is a draft; GitHub will refuse."
	}
	return ""
}

// reviewState describes a review as words in its colour.
func reviewState(state string) string {
	switch state {
	case "APPROVED":
		return sGreen.Render("✓ approved")
	case "CHANGES_REQUESTED":
		return sRed.Render("✗ changes requested")
	case "COMMENTED":
		return sText.Render("commented")
	case "DISMISSED":
		return sDim.Render("dismissed")
	}
	return sDim.Render(strings.ToLower(state))
}

// review submits one review with the line comments you have added to it
// (there may be none), then forgets them.
func (a *App) review(repo string, number int, event, text, done string) tea.Cmd {
	pend := a.pendingFor(repo, number)
	if n := len(pend); n > 0 {
		done += fmt.Sprintf(" with %d comments", n)
	}
	return a.actThen(repo, done, func(ctx context.Context) error {
		return a.client.ReviewWithComments(ctx, repo, number, event, text, pend)
	}, func() tea.Cmd {
		if len(pend) > 0 {
			a.setPending(repo, number, nil)
		}
		a.earnReview(event, 1)
		return nil
	})
}

// newKeys adds the key that opens a pull request for your branch, on your own list started in a checkout.
func (v *pullsView) newKeys(a *App, bs ...Binding) []Binding {
	if v.repo == "" && a.opts.FromCwd && a.opts.StartRepo != "" && a.opts.Branch != "" {
		bs = append(bs, a.newPRKey(a.opts.StartRepo))
	}
	return bs
}

// mergeItems are the ways to merge d: each method the repo allows, and
// auto-merge too, as it is a way to merge, later.
func mergeItems(d gh.PullRequestDetail) []pickItem {
	items := make([]pickItem, 0, 2*len(d.MergeMethods))
	for _, m := range d.MergeMethods {
		items = append(items, pickItem{value: m, label: m, note: sDim.Render(mergeMethodNote[m])})
	}
	switch {
	case d.AutoMerge != nil && d.CanDisableAutoMerge:
		items = append(items, pickItem{value: autoMergeOff, label: "turn off auto-merge", note: sDim.Render("it will no longer merge by itself")})
	case d.AutoMerge == nil && d.AutoMergeAllowed && d.CanEnableAutoMerge:
		for _, m := range d.MergeMethods {
			items = append(items, pickItem{value: autoMergePrefix + m, label: m + " when checks pass", note: sDim.Render("auto-merge: as soon as its checks and reviews allow")})
		}
	}
	return items
}

// The merge picker's values for auto-merge.
const (
	autoMergePrefix = "auto:"
	autoMergeOff    = "auto-off"
)

// autoMergeChoice turns auto-merge on with the method in choice, or off,
// after asking.
func (a *App) autoMergeChoice(repo, label string, d gh.PullRequestDetail, choice string) tea.Cmd {
	about := sWhite.Render(label) + sDim.Render(" · "+d.Title)
	if choice == autoMergeOff {
		return confirm("Turn off auto-merge?", []string{about, "", "It will no longer merge by itself."}, "Turn off", false, func() tea.Cmd {
			return a.act(repo, "Auto-merge is off for "+label, func(ctx context.Context) error {
				return a.client.DisableAutoMerge(ctx, d.ID)
			})
		})
	}
	method := strings.TrimPrefix(choice, autoMergePrefix)
	lines := []string{about, "", "It will be merged into " + d.Base + " with " + method + " as soon as its checks and reviews allow."}
	return confirm("Turn on auto-merge?", lines, "Turn on", false, func() tea.Cmd {
		return a.act(repo, "Auto-merge is on for "+label+" · "+method, func(ctx context.Context) error {
			return a.client.EnableAutoMerge(ctx, d.ID, method)
		})
	})
}
