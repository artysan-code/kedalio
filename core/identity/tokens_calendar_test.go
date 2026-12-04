package identity

import "testing"

func TestCalendarLookupIsOnlyForALiveCalendarToken(t *testing.T) {
	tk, _ := testTokens(t)
	cal, _ := tk.CreateWith(ctx, "phone", "calendar", "titles")
	cloud, _ := tk.Create(ctx, "agent", "cloud")
	if d, ok := tk.LookupCalendar(ctx, cal); !ok || d != "titles" {
		t.Errorf("live calendar token: %q %v", d, ok)
	}
	for name, tok := range map[string]string{"cloud": cloud, "empty": "", "unknown": "kdl_x", "no prefix": "x"} {
		if _, ok := tk.LookupCalendar(ctx, tok); ok {
			t.Errorf("%s token opened the feed", name)
		}
	}
	if err := tk.Revoke(ctx, "phone"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tk.LookupCalendar(ctx, cal); ok {
		t.Error("a revoked token opened the feed")
	}
}
