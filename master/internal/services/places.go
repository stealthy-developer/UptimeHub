package services

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/database/dialect"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// A service can be checked from several places: by its agent and by those in
// AlsoFrom. It is down when more than half of the places that report can't
// reach it, so that trouble on the way from one of them is no outage.
//
// Each place's newest check is kept in service_places. Only one place at a
// time speaks for the service: its results are stored as the service's checks,
// when they agree with what most places see. So the history, the uptime and
// the size of the database are the same as with one place.

// MaxPlaces is how many agents can check one service
const MaxPlaces = 20

// CheckPlaces returns the further agents that check a service, without
// repeats and without the one that it has anyway, or why it can't have them
func CheckPlaces(db *gorm.DB, kind string, agentID *uuid.UUID, want []uuid.UUID) (models.UUIDArray, error) {
	more := models.UUIDArray{}
	for _, id := range want {
		if (agentID == nil || id != *agentID) && !slices.Contains(more, id) {
			more = append(more, id)
		}
	}
	if len(more) > 0 {
		switch {
		case kind == Heartbeat || kind == ContainerCheck:
			return nil, errors.New("only addresses can be checked from several places, not containers and jobs")
		case agentID == nil:
			return nil, errors.New("choose the agent that checks it first")
		case len(more) >= MaxPlaces:
			return nil, fmt.Errorf("a service can be checked from %d places", MaxPlaces)
		}
	}
	if agentID == nil || (len(more) == 0 && kind != checker.Ping) {
		return more, nil
	}
	ids := append([]uuid.UUID{*agentID}, more...)
	var agents []models.Agent
	if err := db.Where("id IN ?", ids).Order("name").Find(&agents).Error; err != nil {
		return nil, err
	}
	for _, id := range more {
		if !slices.ContainsFunc(agents, func(a models.Agent) bool { return a.ID == id }) {
			return nil, errors.New("one of the agents is gone")
		}
	}
	if kind == checker.Ping {
		for _, agent := range agents {
			if err := canPing(agent); err != nil {
				return nil, err
			}
		}
	}
	return more, nil
}

// canPing says why an agent can't check with pings, if it can't
func canPing(agent models.Agent) error {
	if agent.BuiltIn {
		if !checker.CanPing() {
			return errors.New("this server may not send pings: see docs/checks.md for the setting that allows it")
		}
		return nil
	}
	switch can, known := agent.Metadata["ping"].(bool); {
	case !known:
		return fmt.Errorf("agent %s needs version 1.1 or newer to send pings", agent.Name)
	case !can:
		return fmt.Errorf("agent %s may not send pings: see docs/checks.md for the setting that allows it", agent.Name)
	}
	return nil
}

// checkedBy matches the services that an agent checks, alone or with others
func checkedBy(db *gorm.DB, agentID uuid.UUID) *gorm.DB {
	return db.Where(dialect.SQL(db, "(agent_id = ? OR HAS(also_from, ?))"), agentID, agentID)
}

// ServicesOf returns what an agent has to check
func ServicesOf(db *gorm.DB, agentID uuid.UUID) ([]models.Service, error) {
	var svcs []models.Service
	err := checkedBy(db, agentID).Where("type <> ?", Heartbeat).Find(&svcs).Error
	return svcs, err
}

// placesOf returns the agents that check a service, its own first
func placesOf(svc models.Service) []uuid.UUID {
	if svc.AgentID == nil {
		return svc.AlsoFrom
	}
	return append([]uuid.UUID{*svc.AgentID}, svc.AlsoFrom...)
}

// placePatience is how old the newest check of a place may be. An older one
// says nothing: the agent may be busy with something else, or cut off.
func placePatience(svc models.Service) time.Duration {
	return time.Duration(3*svc.CheckInterval+svc.Timeout)*time.Second + 2*time.Minute
}

// places are the newest checks of one service, by agent
type places map[uuid.UUID]*models.ServicePlace

// view is what the places that report see of a service
type view struct {
	working, failing []uuid.UUID // the service's own agent first
}

// down reports whether more than half of them can't reach it
func (v view) down() bool { return len(v.failing) > len(v.working) }

// speaker is the agent whose checks count as the service's: its own one while
// that sees what most see, and otherwise the first that does
func (v view) speaker() uuid.UUID {
	agree := v.working
	if v.down() {
		agree = v.failing
	}
	if len(agree) == 0 {
		return uuid.Nil
	}
	return agree[0]
}

// look sums up what the places see. Agents that are offline don't count.
func (p places) look(svc models.Service, active map[uuid.UUID]bool, now time.Time) view {
	var v view
	for _, id := range placesOf(svc) {
		place := p[id]
		if place == nil || !active[id] || now.Sub(place.SeenAt) > placePatience(svc) {
			continue
		}
		if place.IsUp {
			v.working = append(v.working, id)
		} else {
			v.failing = append(v.failing, id)
		}
	}
	return v
}

// note keeps a new check of a place
func note(place *models.ServicePlace, check models.CheckResult, now time.Time) {
	if check.IsUp {
		place.Failures, place.FailingSince = 0, nil
	} else {
		if place.FailingSince == nil {
			place.FailingSince = &now
		}
		place.Failures++
	}
	place.IsUp, place.StatusCode, place.ResponseTime = check.IsUp, check.StatusCode, check.ResponseTime
	place.ErrorMessage, place.CheckedAt, place.SeenAt = check.ErrorMessage, check.CheckedAt, now
}

// weigh notes the checks of an agent for services with several places, and
// returns the ones that count as the service's
func weigh(tx *gorm.DB, svcs map[uuid.UUID]models.Service, agentID uuid.UUID, checks []models.CheckResult, now time.Time) ([]models.CheckResult, error) {
	ids := make([]uuid.UUID, 0, len(svcs))
	for id := range svcs {
		ids = append(ids, id)
	}
	known, err := loadPlaces(tx, ids)
	if err != nil {
		return nil, err
	}
	active, err := activeAgents(tx)
	if err != nil {
		return nil, err
	}
	active[agentID] = true // it has just reported

	slices.SortStableFunc(checks, func(a, b models.CheckResult) int { return a.CheckedAt.Compare(b.CheckedAt) })
	var counted []models.CheckResult
	changed := map[uuid.UUID]bool{}
	for _, check := range checks {
		svc := svcs[check.ServiceID]
		if known[svc.ID] == nil {
			known[svc.ID] = places{}
		}
		place := known[svc.ID][agentID]
		if place == nil {
			place = &models.ServicePlace{ServiceID: svc.ID, AgentID: agentID}
			known[svc.ID][agentID] = place
		}
		note(place, check, now)
		changed[svc.ID] = true
		if v := known[svc.ID].look(svc, active, now); check.IsUp != v.down() && v.speaker() == agentID {
			counted = append(counted, check)
		}
	}
	if len(changed) == 0 {
		return counted, nil
	}
	rows := make([]models.ServicePlace, 0, len(changed))
	for id := range changed {
		rows = append(rows, *known[id][agentID])
	}
	// All but warned_at, which belongs to PlaceWarnings
	return counted, tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "service_id"}, {Name: "agent_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"is_up", "status_code", "response_time", "error_message",
			"checked_at", "seen_at", "failures", "failing_since"}),
	}).Create(&rows).Error
}

func loadPlaces(db *gorm.DB, services []uuid.UUID) (map[uuid.UUID]places, error) {
	var rows []models.ServicePlace
	if err := db.Where("service_id IN ?", services).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := map[uuid.UUID]places{}
	for i := range rows {
		id := rows[i].ServiceID
		if out[id] == nil {
			out[id] = places{}
		}
		out[id][rows[i].AgentID] = &rows[i]
	}
	return out, nil
}

func activeAgents(db *gorm.DB) (map[uuid.UUID]bool, error) {
	var ids []uuid.UUID
	if err := db.Model(&models.Agent{}).Where("status = ?", AgentStatusActive).Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// onlyFrom returns those services of an agent that no other agent checks right
// now. When it stops, nobody knows how they are. ids limits it to some of
// them; nil means all.
func onlyFrom(db *gorm.DB, agentID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	active, err := activeAgents(db)
	if err != nil {
		return nil, err
	}
	query := checkedBy(db, agentID).Select("id", "agent_id", "also_from")
	if ids != nil {
		query = query.Where("id IN ?", ids)
	}
	var svcs []models.Service
	if err := query.Find(&svcs).Error; err != nil {
		return nil, err
	}
	out := []uuid.UUID{}
	for _, svc := range svcs {
		if !slices.ContainsFunc(placesOf(svc), func(id uuid.UUID) bool { return id != agentID && active[id] }) {
			out = append(out, svc.ID)
		}
	}
	return out, nil
}

// releasePlaces takes agents that are about to be deleted out of the services
// that others check too. The next one takes over from a service's own agent.
func releasePlaces(tx *gorm.DB, agentIDs []uuid.UUID) error {
	var svcs []models.Service
	if err := tx.Where("also_from <> '{}'").Find(&svcs).Error; err != nil {
		return err
	}
	gone := func(id uuid.UUID) bool { return slices.Contains(agentIDs, id) }
	for _, svc := range svcs {
		if svc.AgentID != nil && gone(*svc.AgentID) && svc.Source == models.SourceDiscovered {
			continue // it goes with its agent
		}
		if !slices.ContainsFunc(placesOf(svc), gone) {
			continue
		}
		left := models.UUIDArray(slices.DeleteFunc(placesOf(svc), gone))
		updates := map[string]interface{}{"also_from": models.UUIDArray{}}
		if len(left) > 0 {
			updates["agent_id"], updates["also_from"] = left[0], left[1:]
		}
		if err := tx.Model(&models.Service{}).Where("id = ?", svc.ID).Updates(updates).Error; err != nil {
			return err
		}
	}
	return tx.Where("agent_id IN ?", agentIDs).Delete(&models.ServicePlace{}).Error
}

// ─── What people get to see ─────────────────────────────────────────

// thisServer is what the built-in agent is called next to other places
const thisServer = "this server"

func placeName(agent models.Agent) string {
	if agent.BuiltIn {
		return thisServer
	}
	return agent.Name
}

// Place is what one place sees of a service
type Place struct {
	Agent models.Agent
	// Check is its newest one; nil when there is none that still counts
	Check        *models.CheckResult
	SeenAt       time.Time // when that arrived
	FailingSince *time.Time
}

// PlacesOf returns the places of a service, its own agent first; none when
// there is only one
func PlacesOf(db *gorm.DB, svc models.Service, now time.Time) ([]Place, error) {
	all, err := PlacesOfEach(db, []models.Service{svc}, now)
	return all[svc.ID], err
}

// PlacesOfEach is PlacesOf for several services at once
func PlacesOfEach(db *gorm.DB, svcs []models.Service, now time.Time) (map[uuid.UUID][]Place, error) {
	var ids, agentIDs []uuid.UUID
	for _, svc := range svcs {
		if len(svc.AlsoFrom) > 0 {
			ids, agentIDs = append(ids, svc.ID), append(agentIDs, placesOf(svc)...)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	known, err := loadPlaces(db, ids)
	if err != nil {
		return nil, err
	}
	agents, err := agentsByID(db, agentIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]Place, len(ids))
	for _, svc := range svcs {
		if len(svc.AlsoFrom) == 0 {
			continue
		}
		for _, id := range placesOf(svc) {
			agent, ok := agents[id]
			if !ok {
				continue
			}
			place := Place{Agent: agent}
			if row := known[svc.ID][id]; row != nil && agent.Status == AgentStatusActive && now.Sub(row.SeenAt) <= placePatience(svc) {
				place.SeenAt, place.FailingSince = row.SeenAt, row.FailingSince
				place.Check = &models.CheckResult{ServiceID: svc.ID, AgentID: id, IsUp: row.IsUp, StatusCode: row.StatusCode,
					ResponseTime: row.ResponseTime, ErrorMessage: row.ErrorMessage, CheckedAt: row.CheckedAt}
			}
			out[svc.ID] = append(out[svc.ID], place)
		}
	}
	return out, nil
}

func agentsByID(db *gorm.DB, ids []uuid.UUID) (map[uuid.UUID]models.Agent, error) {
	var agents []models.Agent
	if err := db.Preload("AgentGroup").Where("id IN ?", ids).Find(&agents).Error; err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]models.Agent, len(agents))
	for _, agent := range agents {
		out[agent.ID] = agent
	}
	return out, nil
}

// AttachPlaces fills in FailingFrom of services with several places
func AttachPlaces(db *gorm.DB, svcs []models.Service, now time.Time) error {
	var ids, agentIDs []uuid.UUID
	for _, svc := range svcs {
		if len(svc.AlsoFrom) > 0 {
			ids, agentIDs = append(ids, svc.ID), append(agentIDs, placesOf(svc)...)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	known, err := loadPlaces(db, ids)
	if err != nil {
		return err
	}
	agents, err := agentsByID(db, agentIDs)
	if err != nil {
		return err
	}
	active := map[uuid.UUID]bool{}
	for id, agent := range agents {
		active[id] = agent.Status == AgentStatusActive
	}
	for i := range svcs {
		svc := &svcs[i]
		if len(svc.AlsoFrom) == 0 {
			continue
		}
		for _, id := range known[svc.ID].look(*svc, active, now).failing {
			svc.FailingFrom = append(svc.FailingFrom, placeName(agents[id]))
		}
	}
	return nil
}

// causeFrom adds to the reason of an outage from where the service can't be
// reached
func causeFrom(db *gorm.DB, svc models.Service, reason string, now time.Time) (string, error) {
	if len(svc.AlsoFrom) == 0 || reason == "" {
		return reason, nil
	}
	all, err := PlacesOf(db, svc, now)
	if err != nil {
		return "", err
	}
	// The others may only not have looked since it went down. They are named
	// when they reached it after the last place began to fail.
	var began time.Time
	for _, place := range all {
		if place.FailingSince != nil && place.FailingSince.After(began) {
			began = *place.FailingSince
		}
	}
	var working, failing, reached []string
	for _, place := range all {
		switch name := placeName(place.Agent); {
		case place.Check == nil:
		case place.Check.IsUp:
			working = append(working, name)
			if place.SeenAt.After(began) {
				reached = append(reached, name)
			}
		default:
			failing = append(failing, name)
		}
	}
	switch reporting := len(working) + len(failing); {
	case len(failing) == 0:
		return reason, nil
	case reporting == 1:
		reason += ", from " + failing[0] + ", the only place that reports"
	case len(working) == 0 && reporting == len(all):
		reason += fmt.Sprintf(", from all %d places", reporting)
	case len(working) == 0:
		reason += fmt.Sprintf(", from all %d places that report", reporting)
	default:
		reason += fmt.Sprintf(", from %d of %d places", len(failing), reporting)
		if len(reached) > 0 {
			reason += ". It works from " + strings.Join(reached, ", ")
		}
	}
	if runes := []rune(reason); len(runes) > 255 {
		reason = string(runes[:254]) + "…"
	}
	return reason, nil
}
