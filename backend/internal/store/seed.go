// Package store loads and indexes participant and daily compliance seed data in memory.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"compliance-calendar/internal/compliance"
)

// Participant represents a participant entry from seed/participants.json.
type Participant struct {
	ParticipantID string  `json:"participantId"`
	DeviceID      *string `json:"deviceId"`
	Site          string  `json:"site"`
	EnrolledOn    string  `json:"enrolledOn"`
}

// dailyEntry represents a raw record in seed/daily.json.
type dailyEntry struct {
	ParticipantID string  `json:"participantId"`
	Date          string  `json:"date"`
	WearHours     float64 `json:"wearHours"`
	SyncCount     int     `json:"syncCount"`
}

const defaultSeedStudyID = "alpha"

// Store defines the read-only repository contract for study-scoped participant and daily data.
type Store interface {
	GetParticipant(studyID, participantID string) (Participant, bool)
	ListParticipants(studyID string) []Participant
	GetDailyRecords(studyID, participantID string) map[string]compliance.DailyRecord
}

// SeedStore holds immutable in-memory maps loaded from seed JSON files.
type SeedStore struct {
	participantsOrdered []Participant
	participantsByID    map[string]Participant
	dailyByParticipant  map[string]map[string]compliance.DailyRecord
}

// NewSeedStore reads participants.json and daily.json from seedDir and builds in-memory indexes.
func NewSeedStore(seedDir string) (*SeedStore, error) {
	resolvedDir := resolveSeedDir(seedDir)

	root, err := os.OpenRoot(resolvedDir)
	if err != nil {
		return nil, fmt.Errorf("open seed directory %q: %w", resolvedDir, err)
	}
	defer func() { _ = root.Close() }()

	participantsBytes, err := root.ReadFile("participants.json")
	if err != nil {
		return nil, fmt.Errorf("read participants seed file in %q: %w", resolvedDir, err)
	}

	var rawParticipants []Participant
	if err := json.Unmarshal(participantsBytes, &rawParticipants); err != nil {
		return nil, fmt.Errorf("parse participants seed file in %q: %w", resolvedDir, err)
	}

	dailyBytes, err := root.ReadFile("daily.json")
	if err != nil {
		return nil, fmt.Errorf("read daily seed file in %q: %w", resolvedDir, err)
	}

	var rawDaily []dailyEntry
	if err := json.Unmarshal(dailyBytes, &rawDaily); err != nil {
		return nil, fmt.Errorf("parse daily seed file in %q: %w", resolvedDir, err)
	}

	participantsByID := make(map[string]Participant, len(rawParticipants))
	participantsOrdered := make([]Participant, 0, len(rawParticipants))
	for _, p := range rawParticipants {
		copied := cloneParticipant(p)
		participantsByID[p.ParticipantID] = copied
		participantsOrdered = append(participantsOrdered, copied)
	}

	slices.SortFunc(participantsOrdered, func(a, b Participant) int {
		return strings.Compare(a.ParticipantID, b.ParticipantID)
	})

	dailyByParticipant := make(map[string]map[string]compliance.DailyRecord, len(rawParticipants))
	for _, entry := range rawDaily {
		byDate, ok := dailyByParticipant[entry.ParticipantID]
		if !ok {
			byDate = make(map[string]compliance.DailyRecord)
			dailyByParticipant[entry.ParticipantID] = byDate
		}
		byDate[entry.Date] = compliance.DailyRecord{
			Date:      entry.Date,
			WearHours: entry.WearHours,
			SyncCount: entry.SyncCount,
		}
	}

	return &SeedStore{
		participantsOrdered: participantsOrdered,
		participantsByID:    participantsByID,
		dailyByParticipant:  dailyByParticipant,
	}, nil
}

// GetParticipant returns a participant by study and ID if present.
func (s *SeedStore) GetParticipant(studyID, participantID string) (Participant, bool) {
	if s == nil || !strings.EqualFold(studyID, defaultSeedStudyID) {
		return Participant{}, false
	}
	p, ok := s.participantsByID[participantID]
	if !ok {
		return Participant{}, false
	}
	return cloneParticipant(p), true
}

// ListParticipants returns a defensive copy of all participants in studyID sorted by ID.
func (s *SeedStore) ListParticipants(studyID string) []Participant {
	if s == nil || !strings.EqualFold(studyID, defaultSeedStudyID) {
		return nil
	}
	out := make([]Participant, len(s.participantsOrdered))
	for i, p := range s.participantsOrdered {
		out[i] = cloneParticipant(p)
	}
	return out
}

// GetDailyRecords returns a defensive copy of the date-indexed daily records for a participant in studyID.
func (s *SeedStore) GetDailyRecords(studyID, participantID string) map[string]compliance.DailyRecord {
	if s == nil || !strings.EqualFold(studyID, defaultSeedStudyID) {
		return nil
	}
	src := s.dailyByParticipant[participantID]
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]compliance.DailyRecord, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func cloneParticipant(p Participant) Participant {
	if p.DeviceID != nil {
		val := *p.DeviceID
		p.DeviceID = &val
	}
	return p
}

// resolveSeedDir checks seedDir first, falling back to "./seed" or "../seed" if needed.
func resolveSeedDir(seedDir string) string {
	candidates := []string{seedDir, "./seed", "../seed", "../../seed"}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(candidate, "participants.json")); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return seedDir
}
