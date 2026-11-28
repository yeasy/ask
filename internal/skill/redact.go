package skill

// RedactSecret masks a secret value for display, revealing at most the first
// and last four characters (fewer for short values) so findings can be
// correlated without leaking the credential:
//
//	len < 8   -> "…"            (fully hidden)
//	len < 16  -> "ab…yz"        (2 + 2)
//	otherwise -> "ghp_…a1b2"    (4 + 4)
func RedactSecret(secret string) string {
	r := []rune(secret)
	n := len(r)
	switch {
	case n == 0:
		return ""
	case n < 8:
		return "…"
	case n < 16:
		return string(r[:2]) + "…" + string(r[n-2:])
	default:
		return string(r[:4]) + "…" + string(r[n-4:])
	}
}
