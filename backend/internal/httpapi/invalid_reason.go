package httpapi

import (
	"log/slog"
	"regexp"
	"strings"
)

// invalidRules name a refused request's field and problem as fixed codes,
// never the values the message quotes (#1240). First match wins per problem.
var invalidRules = []struct {
	re   *regexp.Regexp
	code string
}{
	{regexp.MustCompile(`^(components|operations|plants)\[(\d{1,4})\]: (name|made_in|country|id) is required`), "$1[$2].$3:required"},
	{regexp.MustCompile(`^(components|operations)\[(\d{1,4})\]: unknown plant`), "$1[$2].plant:unknown"},
	{regexp.MustCompile(`^plants\[(\d{1,4})\]: duplicate id`), "plants[$1].id:duplicate"},
	{regexp.MustCompile(`^components\[(\d{1,4})\]: hts_alternatives`), "components[$1].hts_alternatives:invalid"},
	{regexp.MustCompile(`^components\[(\d{1,4})\]: hts`), "components[$1].hts:invalid"},
	{regexp.MustCompile(`^textile\.`), "textile:invalid"},
	{regexp.MustCompile(`^at least one component is required`), "components:empty"},
	{regexp.MustCompile(`^product name is required`), "product.name:required"},
	{regexp.MustCompile(`^family ".*" has no template`), "family:unknown"},
	{regexp.MustCompile(`unknown field`), "body:unknown_field"},
	{regexp.MustCompile(`^request body`), "body:invalid"},
	{regexp.MustCompile(`^operations`), "operations:invalid"},
	{regexp.MustCompile(`^exclude_rulings`), "exclude_rulings:invalid"},
	{regexp.MustCompile(`^japan`), "japan:invalid"},
	{regexp.MustCompile(`jurisdiction|market`), "jurisdiction:invalid"},
	{regexp.MustCompile(`^facts`), "facts:invalid"},
	{regexp.MustCompile(`^date`), "date:invalid"},
	// The Draft step's refusals (#1333): which plan the letter was asked for.
	{regexp.MustCompile(`^move_key ".*": run a plan search first`), "plan:missing"},
	{regexp.MustCompile(`^move_key ".*" was rejected`), "move_key:rejected"},
	{regexp.MustCompile(`^move_key ".*" is not in the last plan search`), "move_key:not_found"},
	{regexp.MustCompile(`^target ".*" is not in`), "target:not_compared"},
	{regexp.MustCompile(`^plan_index`), "plan_index:invalid"},
	{regexp.MustCompile(`^(plan_id and move_key|give plan_index or plan_id)`), "move_key:conflict"},
	{regexp.MustCompile(`^format`), "format:invalid"},
	{regexp.MustCompile(`^no country column`), "country:missing"},
	// The AI cost estimate needs imports a year or one group cost to scale from.
	{regexp.MustCompile(`^add imports a year or at least one group cost`), "economics:missing"},
}

const maxInvalidProblems = 8

// invalidReason turns an invalid-input message into codes such as
// "components[4].plant:unknown+family:unknown". Anything unrecognised is
// "other".
func invalidReason(msg string) string {
	msg = strings.TrimPrefix(msg, "invalid input: ")
	var codes []string
	for _, p := range strings.Split(msg, "; ") {
		if len(codes) == maxInvalidProblems {
			break
		}
		p = strings.TrimSpace(p)
		// "known: ..." lists, and the Draft refusals' advice after "; " (#1333),
		// are not a second problem.
		if strings.HasPrefix(p, "known: ") || strings.HasPrefix(p, "only shown plans") || strings.HasPrefix(p, "compare it again") || strings.HasPrefix(p, "start a new case from the demo") {
			continue
		}
		code := "other"
		for _, r := range invalidRules {
			if m := r.re.FindStringSubmatchIndex(p); m != nil {
				code = string(r.re.ExpandString(nil, r.code, p, m))
				break
			}
		}
		codes = append(codes, code)
	}
	if len(codes) == 0 {
		return "other"
	}
	return strings.Join(codes, "+")
}

const invalidCode = `(other|[a-z_]+(\[\d{1,4}\])?(\.[a-z_]+)?:[a-z_]+)`

var invalidReasonRE = regexp.MustCompile(`^` + invalidCode + `(\+` + invalidCode + `){0,7}$`)

// invalidReasonRule lets only invalidReason's shape through the log policy.
func invalidReasonRule(v slog.Value) (slog.Value, bool) {
	return v, v.Kind() == slog.KindString && invalidReasonRE.MatchString(v.String())
}
