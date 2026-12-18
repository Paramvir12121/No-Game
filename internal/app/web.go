package app

import (
	"fmt"
	"hash/fnv"
	"time"

	"nogame/internal/enforcer"
	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/webblock"
)

// syncWeb hands the websites of the active blocks to the web blocker:
// Close and Minimize block a site, Notify lets it through with a
// notification.
func (s *Service) syncWeb(now time.Time) {
	sites := s.resolve(now).Sites()
	list := make(map[string]bool, len(sites))
	for d, dec := range sites {
		list[d] = dec.Action != model.ActionNotify
	}
	s.mu.Lock()
	s.webSites = sites
	voxel := s.voxelWeb
	s.mu.Unlock()
	if voxel {
		list = nil // Voxel Study blocks the websites (handover.go): No-Game's script goes
	}
	s.web.Update(list)
}

// WebStatus says whether website blocking is in place (for Settings and
// the dashboard).
func (s *Service) WebStatus() webblock.Status { return s.web.Status() }

// onWebHit records a request for a listed site and notifies, at most once
// a minute per site.
func (s *Service) onWebHit(h webblock.Hit) {
	now := s.now()
	s.mu.Lock()
	_, dec, ok := policy.SiteMatch(s.webSites, h.Site)
	s.mu.Unlock()
	if !ok {
		return
	}
	// Events are unique per (pid, start, action): a per-site number and
	// the minute keep one row per site per minute however many requests a
	// page makes.
	f := fnv.New32a()
	f.Write([]byte(h.Site))
	ev := model.BlockEvent{At: now, Exe: h.Site, PID: f.Sum32(), ProcCreatedAt: now.Truncate(time.Minute),
		Action: dec.Action, Source: dec.Source.Kind, SourceID: dec.Source.ID, OK: true}
	if h.Blocked && !h.Shown {
		s.maybeOpenBlockPage(h.Site, now)
	}
	inserted, err := s.st.RecordBlockEvent(ev)
	if err != nil {
		s.log.Error("record website block", "err", err)
	}
	if !inserted {
		return
	}
	s.mu.Lock()
	key := "web:" + h.Site
	quiet := now.Sub(s.cooldown[key]) < time.Minute
	if !quiet {
		s.cooldown[key] = now
	}
	s.mu.Unlock()
	if !quiet {
		if h.Blocked {
			s.notifier.Notify("Website blocked", fmt.Sprintf("%s is blocked (%s).", h.Site, dec.Source.Title))
		} else {
			s.notifier.Notify("Distracting website", fmt.Sprintf("%s is on your block list (%s).", h.Site, dec.Source.Title))
		}
	}
	s.emit(Event{Kind: EvBlock, Block: &enforcer.Event{BlockEvent: ev, Title: dec.Source.Title}})
}
