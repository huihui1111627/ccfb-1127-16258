package acceptance

import "testing"

func TestSeededAcceptanceDataset(t *testing.T) {
	if testing.Short() {
		t.Skip("full fixed-seed acceptance is skipped in -short mode")
	}
	res := Run(300000, 20261127)

	if !res.IdentityOK || res.IdentityMismatches != 0 {
		t.Fatalf("online response identity failed: ok=%v mismatches=%d first=%s",
			res.IdentityOK, res.IdentityMismatches, res.FirstMismatch)
	}
	if !res.AllBugsFound {
		for _, f := range res.Findings {
			if !f.Found {
				t.Errorf("planted bug not found: %s %s", f.ID, f.ExpectedField)
			}
		}
		t.Fatal("not all planted bugs were found")
	}
	if !res.AllFeaturesFound {
		for _, f := range res.Findings {
			if f.Found && !f.FeatureFound {
				t.Errorf("cohort feature not found: %s expected %s", f.ID, f.FeatureExpected)
			}
		}
		t.Fatal("not all cohort features were found")
	}
	if !res.ConstantOneYuanFound {
		t.Fatal("constant +1 yuan rounding pattern was not surfaced")
	}
	if res.CleanDiffRequests != 0 {
		t.Fatalf("clean profile had %d false-positive diffs", res.CleanDiffRequests)
	}
	if !res.NoiseFalsePositive {
		t.Fatalf("noise was not ignored at scale: ignored=%d", res.CleanNoiseIgnored)
	}
	if !res.Isolation.ResponsesOK || !res.Isolation.UnderThreshold {
		t.Fatalf("shadow isolation failed: %+v", res.Isolation)
	}
	if res.BugHub.Dropped != 0 {
		t.Fatalf("acceptance pass dropped %d shadow tasks", res.BugHub.Dropped)
	}
}
