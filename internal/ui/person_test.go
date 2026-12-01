package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/vvanouytsel/calamares/internal/gh"
)

// personApp has a page for sam: a pull request opened and one merged, a
// review of yours, an issue, two commits on one day and a run that failed.
func personApp(t *testing.T) (*App, *personView) {
	a := apiApp(t)
	a.me = "you"
	now := time.Now()
	a.repos = []gh.Repo{{FullName: "acme/webshop", HasActions: true, PushedAt: now}}
	a.st.status["acme/webshop"] = []gh.Run{{ID: 128, Name: "CI", RunNumber: 128, Status: "completed", Conclusion: "failure",
		DisplayTitle: "delivery estimates", CreatedAt: now.Add(-40 * time.Minute), Actor: gh.User{Login: "sam"}}}
	v := newPersonView(a, "sam")
	v.at = now
	v.p = gh.Person{Login: "sam", Name: "Sam Kimura",
		Opened: []gh.PersonPR{
			{Repo: "acme/webshop", Number: 57, Title: "feat: delivery estimates", State: "OPEN", CreatedAt: now.Add(-12 * time.Minute)},
			{Repo: "acme/handbook", Number: 54, Title: "docs: onboarding page", State: "MERGED", CreatedAt: now.Add(-20 * 24 * time.Hour), MergedAt: now.Add(-5 * time.Hour)},
		},
		Reviewed: []gh.PersonPR{{Repo: "acme/payments", Number: 62, Title: "fix: refunds", Author: "you", Review: "APPROVED", Reviewed: now.Add(-2 * time.Hour)}},
		Issues:   []gh.PersonIssue{{Repo: "acme/payments", Number: 33, Title: "Refund webhook times out", State: "OPEN", CreatedAt: now.Add(-26 * time.Hour)}},
		Commits: []gh.PersonCommit{
			{Repo: "acme/webshop", SHA: "aaaaaaa1", Message: "feat: estimate per carrier", At: now.Add(-41 * time.Minute)},
			{Repo: "acme/webshop", SHA: "bbbbbbb2", Message: "test: weekends", At: now.Add(-42 * time.Minute)},
		},
		ForYou: []gh.PersonPR{{Repo: "acme/webshop", Number: 57, Title: "feat: delivery estimates", State: "OPEN"}},
		Open: []gh.PersonPR{
			{Repo: "acme/webshop", Number: 57, Title: "feat: delivery estimates", State: "OPEN", CreatedAt: now.Add(-12 * time.Minute)},
			{Repo: "acme/docs", Number: 14, Title: "docs: release notes", State: "OPEN", Draft: true, CreatedAt: now.Add(-41 * 24 * time.Hour)},
		},
		Done:      []gh.PersonPR{{Repo: "acme/handbook", Number: 54, Title: "docs: onboarding page", State: "MERGED", MergedAt: now.Add(-5 * time.Hour)}},
		DoneNext:  "d2",
		OpenCount: 2, MergedCount: 61, ClosedCount: 9,
	}
	a.stack = append(a.stack, v)
	return a, v
}

func TestAPersonPageListsWhatTheyDidNewestFirst(t *testing.T) {
	a, v := personApp(t)
	out := ansi.Strip(a.View())
	var whats []string
	for _, e := range v.rows {
		whats = append(whats, e.whatCell().Text)
	}
	want := "opened #57, CI #128 failed, pushed 2 commits, approved #62, merged #54, opened #33"
	if got := strings.Join(whats, ", "); got != want {
		t.Errorf("activity:\n got %s\nwant %s", got, want)
	}
	wantAll(t, out, "Sam Kimura", "@sam · last 14 days, in repos you can see", "1 awaiting your review", "1 failed run", "1 merged",
		"Activity 6", "Pull requests 72", "Runs 1", "Commits 2", "Reviews 1", "Issues 1", "AGE", "WHAT", "REPO", "TITLE")
	if strings.Contains(out, "opened #48") {
		t.Errorf("a pull request opened before the 14 days should only show for what happened since")
	}
}

func TestAPersonsPullRequestsAreAllTheyOpenedOpenOnesFirst(t *testing.T) {
	a, v := personApp(t)
	press(a, "tab")
	out := ansi.Strip(a.View())
	var whats []string
	for _, e := range v.rows {
		whats = append(whats, e.whatCell().Text)
	}
	if got := strings.Join(whats, ", "); got != "open #57, draft #14, merged #54" {
		t.Errorf("Pull requests should list the open ones, also the old draft, then the merged or closed: %s", got)
	}
	wantAll(t, out, "@sam · 2 open · 61 merged · 9 closed, in repos you can see", "Pull requests 72")
	press(a, "u")
	if _ = a.View(); len(v.rows) != 1 || v.rows[0].ref != "#57" {
		t.Errorf("u should keep the one that asks for your review: %+v", v.rows)
	}
}

func TestMovingToTheBottomOfAPersonsPullRequestsReadsTheNextPage(t *testing.T) {
	fake := withGitHub(t, map[string]string{"/graphql": `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[
		{"number":31,"title":"fix: currency rounding","state":"MERGED","repository":{"nameWithOwner":"acme/webshop"}},
		{"number":54,"title":"docs: onboarding page","state":"MERGED","repository":{"nameWithOwner":"acme/handbook"}}]}}}`})
	a, v := personApp(t)
	press(a, "tab")
	_ = a.View()
	press(a, "down")
	if _ = a.View(); fake.count("/graphql") != 1 || len(v.p.Done) != 2 || v.p.DoneNext != "" {
		t.Fatalf("near the bottom the next page should be read once: %d requests, %d done, next %q", fake.count("/graphql"), len(v.p.Done), v.p.DoneNext)
	}
	press(a, "down", "down")
	if fake.count("/graphql") != 1 {
		t.Errorf("with every page read, moving should read nothing more: %d requests", fake.count("/graphql"))
	}
	fresh := v.p
	fresh.Done, fresh.DoneNext = fresh.Done[:1], "d2"
	v.Update(a, personMsg{id: v.id, p: fresh})
	if len(v.p.Done) != 2 || v.p.DoneNext != "" {
		t.Errorf("reading the person again should keep the pages read: %d done, next %q", len(v.p.Done), v.p.DoneNext)
	}
}

func TestAPersonPanelNamesTheReviewRequestsBetweenYou(t *testing.T) {
	a, _ := personApp(t)
	out := ansi.Strip(a.View())
	wantAll(t, out, "Review requests", "#57 feat: delivery estimates", "for you", "Repositories", "1 pull request · 1 run · 2 commits",
		"Activity per day", "14 days ago", "today")
}

func TestTheViewsOfAPersonKeepTheirKindAndListEachCommit(t *testing.T) {
	a, v := personApp(t)
	press(a, "tab", "tab", "tab")
	if v.view != personCommits {
		t.Fatalf("three tabs should reach Commits, view %d", v.view)
	}
	_ = a.View()
	if len(v.rows) != 2 || v.rows[0].ref != "aaaaaaa" {
		t.Errorf("Commits should list each commit: %+v", v.rows)
	}
	if out := ansi.Strip(a.View()); !strings.Contains(out, "on default branches") {
		t.Errorf("Commits should say GitHub searches only default branches:\n%s", out)
	}
}

func TestInvolvingYouKeepsTheirReviewRequestsAndTheirReviewsOfYours(t *testing.T) {
	a, v := personApp(t)
	press(a, "u")
	_ = a.View()
	var keys []string
	for _, e := range v.rows {
		keys = append(keys, e.whatCell().Text)
	}
	if got := strings.Join(keys, ", "); got != "opened #57, approved #62" {
		t.Errorf("involving you: %s", got)
	}
}

func TestTildeOpensThePageOfWhoeverStartedTheRun(t *testing.T) {
	a := apiApp(t)
	run := gh.Run{ID: 7, Name: "CI", RunNumber: 3, Status: "completed", Conclusion: "success", Actor: gh.User{Login: "sam"}}
	a.stack = append(a.stack, newRunView(a, "acme/webshop", run))
	if !strings.Contains(barOf(a, a.top().Keys(a)), " ~ ") {
		t.Errorf("the run's key bar should offer ~ sam: %s", barOf(a, a.top().Keys(a)))
	}
	press(a, "~")
	if v, ok := a.top().(*personView); !ok || v.login != "sam" {
		t.Fatalf("~ should open sam's page, top is %T", a.top())
	}
	if a.people[0] != "sam" {
		t.Errorf("sam should be remembered for the go-to box: %v", a.people)
	}
}

func TestTheGoToBoxFindsPeopleByAt(t *testing.T) {
	a := apiApp(t)
	a.people = []string{"sam"}
	a.st.prs = []gh.PullRequest{{Repo: "acme/webshop", Number: 1, Title: "x", Author: "robin"}}
	a.pal.update(a, "@sa")
	if len(a.pal.items) == 0 || a.pal.items[0].kind != sugPerson || a.pal.items[0].cmd != "sam" {
		t.Fatalf("@sa should find sam first: %+v", a.pal.items)
	}
	a.pal.update(a, "@alex")
	found := false
	for _, it := range a.pal.items {
		found = found || it.kind == sugPerson && it.cmd == "alex"
	}
	if !found {
		t.Errorf("a login nobody knows yet should still be offered as typed")
	}
	a.mode = modeSearch
	a.pal.sel = 0
	for i, it := range a.pal.items {
		if it.cmd == "alex" {
			a.pal.sel = i
		}
	}
	drive(a, a.execute("@alex"), 0)
	if v, ok := a.top().(*personView); !ok || v.login != "alex" {
		t.Errorf("enter on @alex should open alex's page, top is %T", a.top())
	}
}

func TestLookingForAPersonDoesNotSearchGitHubForRepos(t *testing.T) {
	a := apiApp(t)
	if a.scheduleSearch(":@nosuchuser") != nil {
		t.Errorf("@nosuchuser should not search GitHub for repos named nosuchuser")
	}
	if a.scheduleSearch(":webshop") == nil {
		t.Errorf("webshop should still search GitHub for repos")
	}
}

func TestTheGoToBoxSuggestsMembersOfYourOrganizationsByLoginOrName(t *testing.T) {
	a := apiApp(t)
	a.st.prs = []gh.PullRequest{{Repo: "acme/webshop", Number: 1, Title: "x", Author: "kim-roos"}}
	a.st.members = []gh.Member{{Login: "kim-peeters", Org: "acme"}, {Login: "sk_acme", Name: "Sam Kimura", Org: "acme"}}
	a.pal.update(a, "@kim")
	var got []string
	for _, it := range a.pal.items {
		got = append(got, it.cmd+" "+it.desc)
	}
	want := []string{"kim-roos their page", "kim-peeters their page", "sk_acme Sam Kimura · acme", "kim their page"}
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("@kim suggests %q, want authors of your pull requests, then members by login or name, then the login as typed: %q", got, want)
	}
}

func TestTheMembersAreReadOnceADay(t *testing.T) {
	a := apiApp(t)
	if a.st.loadMembers(a) == nil {
		t.Fatalf("members never read should be read")
	}
	a.st.membersState.end(nil)
	if a.st.loadMembers(a) != nil {
		t.Errorf("members read just now should not be read again")
	}
}
