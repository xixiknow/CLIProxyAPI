package smartops

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/MoeForge/moego/regexp"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/smartops/modeltrace"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/usageledger"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

const candyPrompt = `A sealed bag contains round candies (7 apple, 9 peach, 8 watermelon) and star-shaped candies (7 apple, 6 peach, 4 watermelon). You can select the shape by touch but cannot tell the flavor. Decide how many of each shape to take before drawing. What is the smallest total drawn without replacement that guarantees an apple and a peach of different shapes? Return only the integer.`
const delivery = ` Return only one complete standalone HTML or SVG document. Use inline SVG and CSS. No scripts, external dependencies or Markdown.`

var greeting = regexp.MustCompile(`(?i)^ciallo[!！~～[:blank:]]*(?:[(（]∠・ω[<＜][[:blank:]]*[)）]⌒[☆★]|[(（]≧▽≦[)）]|[(（]\^_\^[)）])`)
var artwork = regexp.MustCompile(`(?is)^\s*(?:(?:<!doctype\s+html[^>]*>\s*)?<html[\s>].*</html>|<svg[\s>].*</svg>)\s*$`)

type Metrics struct {
	HTTP     int      `json:"http_status,omitempty"`
	Model    string   `json:"model"`
	Duration int64    `json:"duration_ms"`
	First    *int64   `json:"ttft_ms"`
	Input    int64    `json:"input_tokens"`
	Cached   int64    `json:"cached_tokens"`
	Output   int64    `json:"output_tokens"`
	Cost     *float64 `json:"cost_usd"`
	Outcome  string   `json:"outcome"`
}

type Result struct {
	Outcome  string               `json:"outcome"`
	Text     string               `json:"text,omitempty"`
	Analysis *modeltrace.Analysis `json:"analysis,omitempty"`
}

func payload(spec Spec, q Question) []byte {
	doc := ojson.NewDocString(`{"store":false,"stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text"}]}]}`)
	prompt := q.Prompt
	if spec.Kind == "pelican" {
		prompt += delivery
	}
	_ = doc.Set("model", spec.Model)
	_ = doc.Set("input.0.content.0.text", prompt)
	if spec.Effort != "" {
		_ = doc.Set("reasoning.effort", spec.Effort)
	}
	return doc.Bytes()
}

func classify(err error) string {
	var status executor.StatusError
	if errors.As(err, &status) {
		n := status.StatusCode()
		if n == 429 || n >= 500 {
			return "transient"
		}
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return "upstream_error"
}

func (s *Service) call(ctx context.Context, id string, spec Spec, q Question) (text string, m Metrics) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	start := time.Now()
	m.Model = spec.Model
	m.Outcome = "incomplete"
	defer func() {
		m.Duration = time.Since(start).Milliseconds()
		if m.Input >= 0 && m.Output >= 0 && m.Input+m.Output > 0 && m.Cached >= 0 && m.Cached <= m.Input {
			if v, ok := usageledger.EstimateDiagnosticCost(s.prices, m.Model, m.Input, m.Cached, m.Output); ok {
				m.Cost = &v
			}
		}
	}()
	stream, err := s.infer(ctx, id, spec.Model, payload(spec, q))
	if err != nil {
		var status executor.StatusError
		if errors.As(err, &status) {
			m.HTTP = status.StatusCode()
		}
		m.Outcome = classify(err)
		return
	}
	if stream == nil || stream.Chunks == nil {
		return
	}
	var buf strings.Builder
	size := 0
	complete := false
	for {
		select {
		case <-ctx.Done():
			m.Outcome = "cancelled"
			return
		case ch, ok := <-stream.Chunks:
			if !ok {
				if complete && strings.TrimSpace(buf.String()) != "" {
					m.HTTP = 200
					m.Outcome = "ok"
					text = strings.TrimSpace(buf.String())
				}
				return
			}
			if ch.Err != nil {
				m.Outcome = classify(ch.Err)
				if buf.Len() > 0 {
					m.Outcome = "incomplete"
				}
				return
			}
			if ch.Incomplete {
				return
			}
			size += len(ch.Payload)
			if size > 4<<20 {
				m.Outcome = "too_large"
				return
			}
			for _, line := range bytes.Split(ch.Payload, []byte{'\n'}) {
				line = bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(line), []byte("data:")))
				if len(line) == 0 || line[0] != '{' {
					continue
				}
				event := ojson.ParseBytes(line)
				delta := ""
				usage := event.Get("usage")
				model := event.Get("model").String()
				switch event.Get("type").String() {
				case "response.output_text.delta":
					delta = event.Get("delta").String()
				case "response.completed":
					r := event.Get("response")
					if status := r.Get("status").String(); status != "" && status != "completed" {
						return
					}
					complete = true
					usage = r.Get("usage")
					model = r.Get("model").String()
					if buf.Len() == 0 {
						for _, item := range r.Get("output").Array() {
							for _, part := range item.Get("content").Array() {
								if part.Get("type").String() == "output_text" {
									delta += part.Get("text").String()
								}
							}
						}
					}
				case "response.failed", "response.incomplete", "error", "response.refusal.delta":
					return
				default:
					delta = event.Get("choices.0.delta.content").String()
					if reason := event.Get("choices.0.finish_reason").String(); reason != "" {
						if reason != "stop" {
							return
						}
						complete = true
					}
				}
				if model != "" {
					m.Model = model
				}
				if usage.Exists() {
					m.Input = usage.Get("input_tokens").Int()
					m.Cached = usage.Get("input_tokens_details.cached_tokens").Int()
					m.Output = usage.Get("output_tokens").Int()
					if usage.Get("prompt_tokens").Exists() {
						m.Input = usage.Get("prompt_tokens").Int()
						m.Cached = usage.Get("prompt_tokens_details.cached_tokens").Int()
						m.Output = usage.Get("completion_tokens").Int()
					}
				}
				if delta != "" {
					if m.First == nil {
						v := time.Since(start).Milliseconds()
						m.First = &v
					}
					if buf.Len()+len(delta) > 2<<20 || strings.ContainsRune(delta, 0) {
						m.Outcome = "too_large"
						return
					}
					buf.WriteString(delta)
				}
			}
		}
	}
}

func evaluate(kind, text string) Result {
	r := Result{Outcome: "pass"}
	switch kind {
	case "candy":
		r.Text = text
		if !candyCorrect(text) {
			r.Outcome = "incorrect"
		}
	case "ciallo":
		r.Text = greeting.FindString(strings.TrimSpace(text))
		if r.Text == "" {
			r.Outcome = "unmatched"
		}
	case "pelican":
		r.Text = text
		r.Outcome = "review"
		if !artwork.MatchString(text) {
			r.Outcome = "invalid_artwork"
		}
	}
	return r
}
