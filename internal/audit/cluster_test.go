package audit

import (
	"slices"
	"testing"
)

func TestClusterNoFalseMergesPochtyPochtiAndKompaniiKompas(t *testing.T) {
	termSessSet := map[string]map[int]bool{
		"почты":    {1: true, 2: true},
		"почти":    {3: true, 4: true},
		"компании": {1: true, 2: true},
		"компаний": {2: true, 3: true},
		"компас":   {4: true, 5: true},
		"шахты":    {1: true, 2: true},
		"шахти":    {3: true, 4: true},
		"колонии":  {1: true, 2: true},
		"колоний":  {2: true, 3: true},
		"колонас":  {4: true, 5: true},
	}
	termPainSessSet := map[string]map[int]bool{
		"почты":    {1: true, 2: true},
		"почти":    {3: true, 4: true},
		"компании": {1: true, 2: true},
		"компас":   {4: true, 5: true},
		"шахты":    {1: true, 2: true},
		"шахти":    {3: true, 4: true},
		"колонии":  {1: true, 2: true},
		"колонас":  {4: true, 5: true},
	}
	res := clusterAndRankTerms(
		termSessSet, termPainSessSet, map[string]map[int]float64{},
		map[string]bool{}, map[string][]string{}, map[string][]string{},
		[]string{"ru", "en"}, true, 25, map[int]string{1: "demo", 2: "demo", 3: "demo", 4: "demo", 5: "demo"},
	)

	mustStaySeparate := [][2]string{
		{"почты", "почти"},
		{"компании", "компас"},
		{"компаний", "компас"},
		{"шахты", "шахти"},
		{"колонии", "колонас"},
		{"колоний", "колонас"},
	}
	for _, rec := range res {
		forms := append([]string{rec.Term}, rec.Variants...)
		for _, pair := range mustStaySeparate {
			if slices.Contains(forms, pair[0]) && slices.Contains(forms, pair[1]) {
				t.Errorf("false merge detected for %q + %q in cluster %+v", pair[0], pair[1], rec)
			}
		}
	}

	// Verify valid non-common inflections колонии + колоний still merged cleanly without колонас.
	mergedColony := false
	for _, rec := range res {
		forms := append([]string{rec.Term}, rec.Variants...)
		if slices.Contains(forms, "колонии") && slices.Contains(forms, "колоний") {
			mergedColony = true
			if rec.Sessions != 3 || rec.SpellingSessions["колонии"] != 2 || rec.SpellingSessions["колоний"] != 2 {
				t.Fatalf("spelling counts must preserve overlap: %+v", rec)
			}
			if slices.Contains(forms, "колонас") {
				t.Errorf("колонас leaked into колонии cluster: %+v", rec)
			}
		}
	}
	if !mergedColony {
		t.Errorf("expected колонии + колоний to merge into one cluster, got %+v", res)
	}
}
