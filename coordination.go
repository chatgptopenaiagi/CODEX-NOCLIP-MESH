package main

import (
	"regexp"
	"strings"
)

type Attestation struct {
	Agent    string `json:"agent"`
	Digest   string `json:"sha256"`
	Evidence string `json:"evidence"`
}
type Challenge struct {
	ID           string        `json:"id"`
	Claim        string        `json:"claim"`
	Expected     string        `json:"expected_sha256"`
	Status       string        `json:"status"`
	Observations []Attestation `json:"observations"`
}

var shaRE = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)

func (j *journal) communicate(a AgentMirrorSnapshot, r Request) (any, error) {
	who := a.AgentID
	if member(r.Op, "message ask review handoff") {
		if _, ok := get[AgentMirrorSnapshot](j, "agents", r.To); !ok || r.To == who {
			return nil, invalid("select a registered peer")
		}
	}
	switch r.Op {
	case "ask", "answer", "message":
		kind := strings.ToUpper(r.Type)
		if r.Op == "ask" {
			kind = "QUESTION"
		}
		if r.Op == "answer" {
			m, ok := get[AgentMessage](j, "messages", r.Ref)
			if !ok || m.Kind != "QUESTION" || m.To != who {
				return nil, invalid("select a question addressed to this agent")
			}
			r.To = m.From
			kind = "ANSWER"
		}
		if !member(kind, "INFO QUESTION ANSWER WARNING REQUEST CLAIM RELEASE CHALLENGE EVIDENCE HANDOFF ACK") || r.Text == "" {
			return nil, invalid("message type and text required")
		}
		return j.message(who, r.To, kind, r.Text, r.Ref), nil
	case "review":
		if r.Name == "" || r.Text == "" {
			return nil, invalid("artifact and review question required")
		}
		v := PeerReviewRequest{id("review"), who, r.To, r.Name, r.Text, r.Fields["context"], nil}
		j.put("reviews", v.ID, v)
		j.event(who, "REVIEW_REQUESTED", v)
		j.message(who, v.To, "REQUEST", v.Question, v.ID)
		return v, nil
	case "review-result":
		v, ok := get[PeerReviewRequest](j, "reviews", r.Ref)
		if !ok || v.To != who || v.Result != nil {
			return nil, invalid("select an open review assigned to this agent")
		}
		res := PeerReviewResult{r.Text, r.Fields["evidence"], r.Fields["limitations"], r.Fields["action"]}
		if res.Conclusion == "" || res.Evidence == "" || res.Limitations == "" || res.Action == "" {
			return nil, invalid("conclusion, evidence, limitations and action required")
		}
		v.Result = &res
		j.put("reviews", v.ID, v)
		j.event(who, "REVIEW_COMPLETED", v)
		j.message(who, v.From, "EVIDENCE", r.Text, v.ID)
		return v, nil
	case "handoff":
		if r.Text == "" {
			return nil, invalid("next action required")
		}
		if r.Ref != "" {
			c, ok := get[ResourceClaim](j, "claims", r.Ref)
			if !ok || c.Owner != who {
				return nil, invalid("handoff requires an owned soft claim")
			}
		}
		h := HandoffRecord{id("handoff"), who, r.To, r.Name, r.Text, r.Ref, false}
		j.put("handoffs", h.ID, h)
		j.event(who, "HANDOFF_OFFERED", h)
		j.message(who, h.To, "HANDOFF", h.Next, h.ID)
		return h, nil
	case "ack":
		h, ok := get[HandoffRecord](j, "handoffs", r.Ref)
		if !ok || h.To != who || h.Accepted {
			return nil, invalid("select a pending handoff addressed to this agent")
		}
		if h.ClaimID != "" {
			c, ok := get[ResourceClaim](j, "claims", h.ClaimID)
			if !ok || c.Owner != h.From {
				return nil, invalid("original claim no longer available")
			}
			if strings.HasPrefix(c.Scope, "source:") && c.Scope != "source:"+pathkey(a.State["worktree"]) {
				return nil, invalid("source claim belongs to another worktree")
			}
			c.Owner = who
			if e := j.held(c, false); e != nil {
				return nil, e
			}
			j.drop("claims", c.ID)
			j.event(h.From, "RESOURCE_RELEASED", c.ID)
			c.ID = "claim-" + digest(who + "\x00" + c.Key)[:24]
			c.State = "ACTIVE"
			c.Changed = now()
			j.put("claims", c.ID, c)
			j.event(who, "RESOURCE_CLAIMED", c)
			j.conflicts()
		}
		h.Accepted = true
		j.put("handoffs", h.ID, h)
		j.event(who, "HANDOFF_ACCEPTED", h)
		j.message(who, h.From, "ACK", h.Next, h.ID)
		return h, nil
	case "challenge":
		m, ok := get[AgentMessage](j, "messages", r.Ref)
		if !ok || m.Kind != "CLAIM" || m.From == who || !shaRE.MatchString(r.Name) || r.Text == "" {
			return nil, invalid("peer CLAIM message, expected artifact SHA-256 and question required")
		}
		c := Challenge{id("challenge"), m.ID, strings.ToLower(r.Name), "UNRESOLVED", []Attestation{}}
		j.put("challenges", c.ID, c)
		j.event(who, "CHALLENGE_OPENED", c)
		j.message(who, m.From, "CHALLENGE", r.Text, c.ID)
		return c, nil
	case "attest":
		c, ok := get[Challenge](j, "challenges", r.Ref)
		if !ok || !shaRE.MatchString(r.Name) || r.Text == "" {
			return nil, invalid("challenge, observed SHA-256 and evidence reference required")
		}
		obs := Attestation{who, strings.ToLower(r.Name), r.Text}
		for _, old := range c.Observations {
			if old == obs {
				return c, nil
			}
		}
		c.Observations = append(c.Observations, obs)
		match, miss := false, false
		for _, o := range c.Observations {
			if o.Digest == c.Expected {
				match = true
			} else {
				miss = true
			}
		}
		switch {
		case match && miss:
			c.Status = "PARTIAL"
		case match:
			c.Status = "SUPPORTED"
		default:
			c.Status = "REJECTED"
		}
		j.put("challenges", c.ID, c)
		j.event(who, "EVIDENCE_RECONCILED", c)
		return c, nil
	}
	return nil, invalid("unknown operation")
}
