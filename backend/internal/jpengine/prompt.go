package jpengine

import (
	"fmt"
	"strings"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/corpus"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpprompt"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jprules"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

const systemPrompt = jpprompt.System

type modelAnswer struct {
	Outcome      string   `json:"outcome"`
	Criterion    string   `json:"criterion"`
	Origin       string   `json:"origin_country"`
	DecidingRule string   `json:"deciding_rule"`
	Confidence   *float64 `json:"confidence"`
	Reasoning    string   `json:"reasoning"`
	Cited        []string `json:"cited_rulings"`
}

func (a modelAnswer) validate() error {
	if a.Confidence == nil || *a.Confidence < 0 || *a.Confidence > 1 || cleanText(a.Reasoning) == "" {
		return fmt.Errorf("japan preference: confidence or reasoning invalid: %w", llm.ErrBadResponse)
	}
	switch a.Outcome {
	case Qualifies:
		if _, ok := resolveOrigin(a.Origin); !ok || cleanText(a.DecidingRule) == "" {
			return fmt.Errorf("japan preference: qualifying answer has no single origin country or rule: %w", llm.ErrBadResponse)
		}
		switch a.Criterion {
		case "WO", "PE", "CC", "CTH", "CTSH", "RVC", "SP":
			return nil
		}
	case DoesNotQualify, Undetermined:
		if a.Criterion == "NONE" && a.Origin == "" {
			return nil
		}
	}
	return fmt.Errorf("japan preference: prediction fields disagree: %w", llm.ErrBadResponse)
}

var answerSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"outcome":        map[string]any{"type": "string", "enum": []string{Qualifies, DoesNotQualify, Undetermined}},
		"criterion":      map[string]any{"type": "string", "enum": []string{"WO", "PE", "CC", "CTH", "CTSH", "RVC", "SP", "NONE"}},
		"origin_country": map[string]any{"type": "string"},
		"deciding_rule":  map[string]any{"type": "string"},
		"confidence":     map[string]any{"type": "number", "minimum": 0, "maximum": 1},
		"reasoning":      map[string]any{"type": "string"},
		"cited_rulings":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	},
	"required":             []string{"outcome", "criterion", "origin_country", "deciding_rule", "confidence", "reasoning", "cited_rulings"},
	"additionalProperties": false,
}

func userPrompt(agreement, hs, facts string, rules []jprules.Evidence, precedents []domain.Ruling) string {
	text, _ := userPromptParts(agreement, hs, facts, rules, precedents)
	return text
}

func userPromptParts(agreement, hs, facts string, rules []jprules.Evidence, precedents []domain.Ruling) (string, int) {
	var b strings.Builder
	fmt.Fprintf(&b, jpprompt.HeaderFormat, agreement, hs)
	for _, rule := range rules {
		fmt.Fprintf(&b, "\n[%s]\n%s\n", rule.Citation, rule.Text)
	}
	if len(precedents) > 0 {
		b.WriteString(jpprompt.Earlier)
		for _, r := range precedents {
			fmt.Fprintf(&b, "\n[%s | %s] FACTS: %s"+jpprompt.CustomsAnswer+"%s\n",
				r.ID, r.Date.Format("2006-01-02"), corpus.Truncate(r.Facts, engine.PrecedentFactsRunes), r.Holding)
		}
	}
	b.WriteString(jpprompt.FactsDelimiter)
	publicEnd := b.Len()
	b.WriteString(corpus.Truncate(facts, engine.FactsRunes))
	return b.String(), publicEnd
}
