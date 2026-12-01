package enforce

import (
	"context"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// GuardModel wraps a RAW provider client. It must be applied directly to the
// provider and everything else (metering, pacing, retry, hedging, fallback,
// logging) goes above it, so every provider attempt, including each retry,
// hedge and fallback, is prepared and checked. role names the client for
// readiness ("primary", "fallback", "japan").
func (rt *Runtime) GuardModel(raw llm.Model, role string) llm.Model {
	rt.mark("model:" + role)
	return &guardedModel{rt: rt, next: raw}
}

type guardedModel struct {
	rt   *Runtime
	next llm.Model
}

func (g *guardedModel) Provider() string { return g.next.Provider() }

func (g *guardedModel) Generate(ctx context.Context, req llm.Request) (llm.Response, error) {
	prep, err := g.rt.prepare(ctx, req)
	if err != nil {
		return llm.Response{}, err
	}
	resp, err := g.next.Generate(ctx, prep.req)
	if err != nil {
		return resp, err
	}
	if err := g.rt.afterResponse(prep, resp); err != nil {
		return llm.Response{}, err
	}
	return resp, nil
}

// GuardEmbedder wraps a RAW embedder the same way.
func (rt *Runtime) GuardEmbedder(raw llm.Embedder, role string) llm.Embedder {
	rt.mark("embedder:" + role)
	return &guardedEmbedder{rt: rt, next: raw}
}

type guardedEmbedder struct {
	rt   *Runtime
	next llm.Embedder
}

func (g *guardedEmbedder) Embed(ctx context.Context, model string, texts []string, dims int) ([][]float32, llm.Usage, error) {
	if !modelShape.MatchString(model) {
		return nil, llm.Usage{}, errProtocol
	}
	msgs := make([]llm.Message, len(texts))
	for i, t := range texts {
		msgs[i] = llm.Message{Role: llm.RoleUser, Content: t}
	}
	prep, err := g.rt.prepare(ctx, llm.Request{Model: model, Messages: msgs})
	if err != nil {
		return nil, llm.Usage{}, err
	}
	out := make([]string, len(texts))
	for i, m := range prep.req.Messages {
		out[i] = m.Content
		if prep.op != nil {
			out[i], err = confidential.SemanticQuery(prep.view, m.Content)
			if err != nil {
				return nil, llm.Usage{}, fromCore(err)
			}
		}
	}
	return g.next.Embed(ctx, model, out, dims)
}

type prepared struct {
	req  llm.Request
	view confidential.View
	op   *Operation
	ns   string
}

// maxProjectionPasses bounds the fixpoint; the backstop below refuses whatever
// a last pass still leaves behind.
const maxProjectionPasses = 4

// prepare is the single gate every raw send passes through.
func (rt *Runtime) prepare(ctx context.Context, req llm.Request) (prepared, error) {
	owned, err := snapshotRequest(req)
	if err != nil {
		return prepared{}, err
	}
	req = owned
	if rt.isProbe(ctx, req) {
		return prepared{req: req}, nil
	}
	op, ok := OperationFrom(ctx)
	if !ok || op.rt != rt {
		return prepared{}, errNoOperation
	}
	switch op.purpose {
	case confidential.PurposePublicQuery:
		return rt.preparePublic(ctx, req)
	case confidential.PurposeCustomerWorkflow, confidential.PurposeMCPModel:
		return rt.prepareCustomer(ctx, op, req)
	}
	return prepared{}, errPurpose
}

// preparePublic admits a request only if the automatic detector finds nothing
// private in it and it carries no token and no media. There is nothing to
// project: a hit is a refusal.
func (rt *Runtime) preparePublic(ctx context.Context, req llm.Request) (prepared, error) {
	if rt.det == nil {
		return prepared{}, errNotPublic
	}
	w := newRewriter(func(s string) (string, error) {
		if confidential.TokenPattern.MatchString(s) {
			return "", confidential.ErrUnknownToken
		}
		d, err := rt.det.Detect(ctx, s, confidential.NewInventory())
		if err != nil {
			return "", err
		}
		if len(d.Spans) > 0 {
			return "", confidential.ErrAmbiguousEntity
		}
		return s, nil
	}, nil, "")
	if _, err := w.request(req); err != nil {
		var pe *Error
		if asErr(err, &pe) && pe.outcome == "sanitization_failed" {
			return prepared{}, errNotPublic
		}
		return prepared{}, err
	}
	return prepared{req: req}, nil
}

func (rt *Runtime) prepareCustomer(ctx context.Context, op *Operation, req llm.Request) (prepared, error) {
	// A send always re-validates in full: authorization, policy and source
	// currency, deletion, lease lifetime.
	if _, err := op.validate(ctx, true); err != nil {
		return prepared{}, err
	}
	d, err := digest(req)
	if err != nil {
		return prepared{}, errProtocol
	}
	literals, d, err := boundJapanLiterals(ctx, op, req, d)
	if err != nil {
		return prepared{}, err
	}
	if literals == nil {
		if literals, d, err = boundPublicLiterals(ctx, op, req, d); err != nil {
			return prepared{}, err
		}
	}
	op.mu.Lock()
	if fr, ok := op.frozen[d]; ok {
		ns := scopeNamespace(op.ref.Scope)
		op.mu.Unlock()
		out, err := snapshotRequest(fr.req)
		if err != nil {
			return prepared{}, err
		}
		return prepared{req: out, view: fr.view, op: op, ns: ns}, nil
	}
	sc, principal, purpose := op.ref.Scope, op.principal, op.purpose
	groups := append([]string(nil), op.groups...)
	op.mu.Unlock()

	ns := scopeNamespace(sc)
	var out llm.Request
	var projectedLiterals promptLiterals
	prep, err := rt.svc.Prepare(ctx, principal, sc, purpose, func(pr *confidential.Projector) error {
		pr.AllowFunctionalIDs(groups...)
		// Project from the ORIGINAL request until the vocabulary stops
		// growing: a value found in one string is then replaced in every
		// other string, whichever order the detector met them in.
		for pass := 0; ; pass++ {
			pr.SeedKnown()
			known := pr.Known()
			w := newRewriter(func(s string) (string, error) { return pr.Text(confidential.FieldFree, s) }, rt.prov, ns)
			w.trusted = func(s string) (string, error) { return pr.ServerText(confidential.FieldFree, s) }
			w.literals = literals
			var err error
			if out, err = w.request(req); err != nil {
				return err
			}
			projectedLiterals = w.projected
			if pr.Known() == known || pass >= maxProjectionPasses {
				return nil
			}
		}
	})
	if err != nil {
		var pe *Error
		if asErr(err, &pe) {
			return prepared{}, pe
		}
		return prepared{}, fromCore(err)
	}
	// Backstop, not detector: every token must belong to this context and no
	// value this context already holds may remain in any string.
	if err := requestStrings(out, func(s string) error {
		if err := prep.View.CheckTokens(s); err != nil {
			return fromCore(err)
		}
		return nil
	}); err != nil {
		return prepared{}, err
	}
	if err := requestStringsOutsideLiterals(out, projectedLiterals, func(s string, server bool) error {
		// SeedKnown leaves plant ids unprojected, so a plant id (often a plain
		// word such as "assembly") in the server's own instruction text is not
		// a leak; the same word in any user-supplied string still is.
		for _, sp := range prep.View.FindKnown(s) {
			if !server || sp.Class != confidential.ClassPlantID {
				return errLeft
			}
		}
		return nil
	}); err != nil {
		return prepared{}, err
	}
	retained, err := snapshotRequest(out)
	if err != nil {
		return prepared{}, err
	}
	op.setRef(prep.Context)
	op.mu.Lock()
	if op.frozen != nil {
		if len(op.order) >= frozenMax {
			delete(op.frozen, op.order[0])
			op.order = op.order[1:]
		}
		op.frozen[d] = frozenRequest{req: retained, view: prep.View}
		op.order = append(op.order, d)
	}
	op.mu.Unlock()
	return prepared{req: out, view: prep.View, op: op, ns: ns}, nil
}

// afterResponse checks what came back and records its protocol metadata.
func (rt *Runtime) afterResponse(p prepared, resp llm.Response) error {
	if p.op == nil {
		return nil
	}
	if err := p.view.CheckTokens(resp.Text); err != nil {
		return fromCore(err)
	}
	for _, c := range resp.ToolCalls {
		if err := jsonStrings(c.Args, func(s string) error {
			if err := p.view.CheckTokens(s); err != nil {
				return fromCore(err)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	for _, c := range resp.ToolCalls {
		rt.prov.record(p.ns, c.Name, c.ID, c.Signature)
	}
	return nil
}
