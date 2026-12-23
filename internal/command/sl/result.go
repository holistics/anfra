package sl

import (
	"fmt"
	"strings"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/semanticlayer"
)

// SLResult is the models a semantic-layer command generated, written or found up
// to date. Each model's AML is in its file.
type SLResult struct {
	Message string    `json:"message" doc:"how many models were written, and how many were already up to date"`
	Models  []SLModel `json:"models" doc:"each model generated, in the order asked for"`
}

// SLModel is one model a semantic-layer command generated.
type SLModel struct {
	Name     string   `json:"name" doc:"the model's fully qualified name"`
	Path     string   `json:"path" doc:"the AML file's path relative to the repo"`
	Changed  bool     `json:"changed" doc:"whether the file was written: a new model, or one whose content changed"`
	Warnings []string `json:"warnings" pretty:"-" doc:"columns or fields that need attention"`
}

func newResult(models []semanticlayer.Model) SLResult {
	result := SLResult{Models: make([]SLModel, len(models))}
	written := 0
	for i, m := range models {
		result.Models[i] = SLModel{Name: m.Name, Path: m.Path, Changed: m.Changed, Warnings: m.Warnings}
		if m.Changed {
			written++
		}
	}
	result.Message = message(written, len(models)-written)
	return result
}

// message says how many models were written, and how many were up to date.
func message(written, upToDate int) string {
	var sentences []string
	if written > 0 || upToDate == 0 {
		sentences = append(sentences, fmt.Sprintf("Wrote %s.", countOf(written)))
	}
	if upToDate == 1 {
		sentences = append(sentences, "1 model is up to date.")
	} else if upToDate > 1 {
		sentences = append(sentences, fmt.Sprintf("%d models are up to date.", upToDate))
	}
	return strings.Join(sentences, " ")
}

func countOf(models int) string {
	if models == 1 {
		return "1 model"
	}
	return fmt.Sprintf("%d models", models)
}

// Warnings lets the pretty format report each model's warnings on stderr.
func (r SLResult) Warnings() []command.AnswerWarning {
	var warnings []command.AnswerWarning
	for _, m := range r.Models {
		for _, warning := range m.Warnings {
			warnings = append(warnings, command.AnswerWarning{Code: "sl_warning", Message: fmt.Sprintf("Model %q: %s", m.Name, warning)})
		}
	}
	return warnings
}
