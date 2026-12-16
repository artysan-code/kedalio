package memory

import (
	"kedalio/core/memory/search"
	"slices"
	"testing"
)

// skillIsland: a know-how page of the skills area that nothing links to, and a project whose log and guide link
// each other and the project, all saying the words of a general question.
func skillIsland(t *testing.T) (*Store, *search.Index, string) {
	s, ix := recallStore(t)
	skill := s.Areas.Skills + "/tracker-health-and-limits.md"
	write(t, s, skill, pageOf("Tracker health and limits", "What the tracker status light says, and how long to wait when the light is red: reboot once, then wait forty minutes."))
	write(t, s, "projects/van-rollout.md", pageOf("Van rollout", "Fit the vans with trackers. The tracker light is red on van three.\n\n## Relations\n\n- log [[notes/van-log]]\n- guide [[notes/van-guide]]\n"))
	write(t, s, "notes/van-log.md", pageOf("Van log", "The tracker light was red again, waited, still red.\n\n## Relations\n\n- project [[projects/van-rollout]]\n"))
	write(t, s, "notes/van-guide.md", pageOf("Van guide", "Mount the tracker; the light blinks while it starts.\n\n## Relations\n\n- project [[projects/van-rollout]]\n"))
	return s, ix, skill
}

func TestRecallAGeneralQuestionFindsTheSkillPageFirstThoughItIsLinkedFromNothing(t *testing.T) {
	s, ix, skill := skillIsland(t)
	got := shown(recall(t, s, ix, "the tracker light is red, how long do I wait", RecallOptions{Budget: 4000}))
	if len(got) == 0 || got[0] != skill {
		t.Errorf("the skill page is not first: %v", got)
	}
}

// A question that names the project and also holds the skill page's words keeps the project first: the boost only
// settles a general question, it does not lift the skill over the page the question is about.
func TestRecallAQuestionNamingTheProjectKeepsItAheadOfTheSkillPage(t *testing.T) {
	s, ix, skill := skillIsland(t)
	got := shown(recall(t, s, ix, "van rollout tracker light status", RecallOptions{Budget: 4000}))
	if len(got) == 0 || got[0] != "projects/van-rollout.md" {
		t.Errorf("the project is not first: %v (skill %s)", got, skill)
	}
	if !slices.Contains(got, skill) {
		t.Errorf("the skill page is not in the answer at all: %v", got)
	}
}
