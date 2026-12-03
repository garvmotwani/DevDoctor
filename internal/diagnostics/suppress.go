package diagnostics

// Suppress removes the diagnostics whose IDs the project asked DevDoctor to
// leave out, and reports which suppressions actually matched something.
//
// The project's request lives in .devdoctorignore and is read by the scanner, so
// this function stays a pure filter: order is preserved, nothing is re-created,
// and a suppressed diagnostic simply does not appear. Because a suppression can
// hide a real finding, the matching IDs are returned and every renderer states
// them — a project that silences a rule always sees that it did.
//
// An ID that matches no diagnostic is not reported: it changed nothing, and
// naming it would suggest the rule had fired.
func Suppress(diags []Diagnostic, ids []string) (kept []Diagnostic, suppressed []string) {
	if len(ids) == 0 {
		return diags, nil
	}
	asked := make(map[string]bool, len(ids))
	for _, id := range ids {
		asked[id] = true
	}

	seen := make(map[string]bool, len(ids))
	for _, d := range diags {
		if asked[d.ID] {
			if !seen[d.ID] {
				seen[d.ID] = true
				suppressed = append(suppressed, d.ID)
			}
			continue
		}
		kept = append(kept, d)
	}
	return kept, suppressed
}
