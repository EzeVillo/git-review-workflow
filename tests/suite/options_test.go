package suite

import (
	"strings"
	"testing"
)

// Options that make no sense together. Accepting one of these would run something
// other than what was asked, so each has to say what is wrong and touch nothing.
func TestOptions(t *testing.T) {
	const token = "1111111111111111111111111111111111111111"
	for verb, cases := range sorted(map[string][][2]string{
		"config": {
			{"--unset", "--unset requires a key"},
			{"--unset base --unset remote", "--unset given more than once"},
			{"--unset base develop", "unexpected argument develop"},
			{"--unset base --porcelain", "--porcelain and --unset are mutually exclusive"},
			{"base develop extra", "unexpected argument extra"},
			{"base -- develop extra", "unexpected argument extra"},
			{"base --other", "unknown option --other"},
			{"base --local", "--local, --offline and --delta require --porcelain"},
			{"base --offline", "--local, --offline and --delta require --porcelain"},
			{"base --delta", "--local, --offline and --delta require --porcelain"},
			{"--compare develop feature/x", "--compare requires --porcelain"},
			{"--deltas-only feature/x", "--deltas-only requires --porcelain and one branch"},
			{"--from-draft feature/x", "--from-draft requires --porcelain and one branch"},
			{"--porcelain --compare", "--compare requires two revisions or a comparison draft"},
			{"--porcelain --compare --local develop feature/x", "--compare cannot be combined with --local, --offline or --delta"},
			{"--porcelain --compare --offline develop feature/x", "--compare cannot be combined with --local, --offline or --delta"},
			{"--porcelain --compare --delta develop feature/x", "--compare cannot be combined with --local, --offline or --delta"},
			{"--porcelain --deltas-only", "--deltas-only requires --porcelain and one branch"},
			{"--porcelain --deltas-only --delta feature/x", "--deltas-only requires --porcelain and one branch"},
			{"--porcelain --from-draft", "--from-draft requires --porcelain and one branch"},
			{"--porcelain --from-draft --deltas-only feature/x", "--from-draft requires --porcelain and one branch"},
			{"--porcelain feature/x develop", "unexpected argument develop"},
			{"--porcelain --delta", "--delta requires a branch with --porcelain"},
			{"--porcelain --local", "--local and --offline require a branch with --porcelain"},
			{"--porcelain --offline", "--local and --offline require a branch with --porcelain"},
		},
		"compare": {
			{"--keys --step develop feature/x", "--keys cannot be combined with --step"},
			{"--keys --no-walk develop feature/x", "--keys cannot be combined with --no-walk"},
			{"--draft", "--draft requires one comparison draft"},
			{"--draft develop feature/x", "--draft requires one comparison draft"},
			{"--draft --prepared=" + token + " compare/one", "--draft cannot be combined with --prepared"},
			{"--sources", "--sources requires --porcelain and no revisions"},
			{"--sources --porcelain develop", "--sources requires --porcelain and no revisions"},
			{"--sources --porcelain --step", "comparison query cannot be combined with reading options"},
			{"--prepare develop feature/x", "--prepare requires --porcelain and two revisions"},
			{"--prepare --porcelain develop", "--prepare requires --porcelain and two revisions"},
			{"--prepare --porcelain develop develop", "develop and develop are the same commit; nothing to compare"},
			{"--prepare --porcelain missing develop", "unknown commit: missing"},
			{"--prepare --porcelain develop missing", "unknown commit: missing"},
			{"--release", "--release requires a prepared comparison token"},
			{"--release --porcelain " + token, "--release requires a prepared comparison token"},
			{"--release develop", "invalid prepared comparison"},
		},
		"finish": {
			{"--destinations", "use --destinations with --porcelain alone"},
			{"--destinations --porcelain --onto-source", "use --destinations with --porcelain alone"},
			{"--destinations --porcelain --resume", "use --destinations with --porcelain alone"},
			{"--destinations --porcelain --abort", "use --destinations with --porcelain alone"},
			{"--destinations --porcelain --force", "use --destinations with --porcelain alone"},
			{"--porcelain", "invalid finish options"},
			{"--resume --update-source", "invalid finish options"},
			{"--workspace --onto-source", "combine --workspace only with --resume"},
			{"--workspace --abort", "combine --workspace only with --resume"},
			{"--workspace --workspace", "--workspace given more than once"},
		},
		"comments": {
			{"entries --document local", "entries requires --porcelain"},
			{"entries --porcelain", "--document requires local or shared"},
			{"status --porcelain --all --context " + token, "--all and --context are mutually exclusive"},
			{"init --document local --use-context short", "invalid comments context token"},
			{"init --document local --document shared", "repeated --document"},
			{"init --document", "--document requires a value"},
			{"init --document local -- more", "unexpected comments argument: more"},
			{"prepare --check", "prepare requires --context; --porcelain requires --check"},
			{"prepare --porcelain --context " + token, "prepare requires --context; --porcelain requires --check"},
		},
	}) {
		published.run(t, verb+" refuses options that make no sense together", func(r *repo) {
			// With a review open, so that nothing else is in the way.
			r.review("start", "feature/x").ok()
			before := r.snapshot()
			for _, c := range cases {
				res := r.review(append([]string{verb}, strings.Fields(c[0])...)...).exits(1)
				if first, _, _ := strings.Cut(res.stderr, "\n"); first != "error: "+c[1] {
					res.report("expected first the error: " + c[1])
				}
				r.equal(res.stdout, "")
				r.sameState(before)
			}
		})
	}
}
