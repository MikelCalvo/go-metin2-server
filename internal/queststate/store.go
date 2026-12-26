package queststate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

var (
	ErrStorePathRequired = errors.New("quest state store path is required")
	ErrSnapshotNotFound  = errors.New("quest state snapshot not found")
	ErrInvalidSnapshot   = errors.New("invalid quest state snapshot")
)

const (
	TransitionReasonInvalidTransition    = "invalid_transition"
	TransitionReasonCurrentValueMismatch = "current_value_mismatch"
)

type Flag struct {
	Character string `json:"character"`
	QuestRef  string `json:"quest_ref"`
	Name      string `json:"name"`
	Value     uint32 `json:"value"`
}

type Snapshot struct {
	Flags []Flag `json:"flags"`
}

type SnapshotSummary struct {
	FlagCount      int      `json:"flag_count"`
	Characters     []string `json:"characters"`
	QuestRefs      []string `json:"quest_refs"`
	FlagKeys       []string `json:"flag_keys"`
	CrashTempCount int      `json:"crash_temp_count,omitempty"`
	CrashTempFiles []string `json:"crash_temp_files,omitempty"`
}

type FlagSnapshot struct {
	QuestRef string `json:"quest_ref"`
	Name     string `json:"name"`
	Value    uint32 `json:"value"`
}

type CharacterSnapshot struct {
	Character string         `json:"character"`
	Flags     []FlagSnapshot `json:"flags"`
}

// QuestSnapshot is a deterministic read-only projection of all persisted
// non-zero flags for one quest ref. It is an operator/debug shape only and does
// not define quest objectives, trigger rules, rewards, or client quest packets.
type QuestSnapshot struct {
	QuestRef   string              `json:"quest_ref"`
	FlagCount  int                 `json:"flag_count"`
	Characters []CharacterSnapshot `json:"characters"`
}

// Overview is a deterministic read-only projection of the whole committed
// quest-state snapshot. It is an operator/debug shape only and does not define
// quest objectives, trigger rules, rewards, or client quest packets.
type Overview struct {
	FlagCount      int                 `json:"flag_count"`
	CharacterCount int                 `json:"character_count"`
	QuestCount     int                 `json:"quest_count"`
	QuestRefs      []string            `json:"quest_refs,omitempty"`
	Characters     []CharacterSnapshot `json:"characters,omitempty"`
	Quests         []QuestSnapshot     `json:"quests,omitempty"`
}

type Transition struct {
	Character string `json:"character"`
	QuestRef  string `json:"quest_ref"`
	Flag      string `json:"flag"`
	From      uint32 `json:"from"`
	To        uint32 `json:"to"`
}

type TransitionResult struct {
	Applied      bool   `json:"applied"`
	Reason       string `json:"reason,omitempty"`
	CurrentValue uint32 `json:"current_value"`
}

type TransitionApplyResult struct {
	Transition Transition       `json:"transition"`
	Result     TransitionResult `json:"result"`
	Summary    SnapshotSummary  `json:"summary"`
}

type Store interface {
	Load() (Snapshot, error)
	Save(Snapshot) error
}

type FileStore struct {
	path string
}

func NewFileStore(path string) *FileStore {
	return &FileStore{path: path}
}

var durableSyncDisabledForTest bool

// DisableDurableSyncForTest skips fsync calls in this package until the
// returned restore function is called. It is intended for high-volume tests
// that assert runtime behavior, not crash durability.
func DisableDurableSyncForTest() func() {
	previous := durableSyncDisabledForTest
	durableSyncDisabledForTest = true
	return func() { durableSyncDisabledForTest = previous }
}

func (s *FileStore) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *FileStore) syncStoreDir(dir string) error {
	if s == nil || durableSyncDisabledForTest {
		return nil
	}
	return syncStoreDir(dir)
}

func (s *FileStore) syncFile(file *os.File) error {
	if s == nil || durableSyncDisabledForTest {
		return nil
	}
	return file.Sync()
}

func NormalizeSnapshot(snapshot Snapshot) Snapshot {
	return normalizeSnapshot(snapshot)
}

func ValidSnapshot(snapshot Snapshot) bool {
	return validateSnapshot(normalizeSnapshot(snapshot)) == nil
}

func SummarizeSnapshot(snapshot Snapshot) (SnapshotSummary, error) {
	normalized := normalizeSnapshot(snapshot)
	if err := validateSnapshot(normalized); err != nil {
		return SnapshotSummary{}, err
	}
	return summarizeSnapshot(normalized), nil
}

func OverviewSnapshot(snapshot Snapshot) (Overview, error) {
	normalized := normalizeSnapshot(snapshot)
	if err := validateSnapshot(normalized); err != nil {
		return Overview{}, err
	}
	summary := summarizeSnapshot(normalized)
	overview := Overview{
		FlagCount:      summary.FlagCount,
		CharacterCount: len(summary.Characters),
		QuestCount:     len(summary.QuestRefs),
		QuestRefs:      cloneStrings(summary.QuestRefs),
	}
	for _, character := range summary.Characters {
		snapshot, ok, err := CharacterSnapshotFor(normalized, character)
		if err != nil {
			return Overview{}, err
		}
		if ok {
			overview.Characters = append(overview.Characters, snapshot)
		}
	}
	for _, questRef := range summary.QuestRefs {
		snapshot, ok, err := QuestSnapshotFor(normalized, questRef)
		if err != nil {
			return Overview{}, err
		}
		if ok {
			overview.Quests = append(overview.Quests, snapshot)
		}
	}
	return overview, nil
}

func ApplyTransition(snapshot Snapshot, transition Transition) (Snapshot, TransitionResult) {
	transition = normalizeTransition(transition)
	if !validTransition(transition) {
		return snapshot, TransitionResult{Reason: TransitionReasonInvalidTransition}
	}

	normalized := normalizeSnapshot(snapshot)
	if err := validateSnapshot(normalized); err != nil {
		return snapshot, TransitionResult{Reason: TransitionReasonInvalidTransition}
	}

	currentValue := uint32(0)
	currentIndex := -1
	for i, flag := range normalized.Flags {
		if flag.Character == transition.Character && flag.QuestRef == transition.QuestRef && flag.Name == transition.Flag {
			currentValue = flag.Value
			currentIndex = i
			break
		}
	}
	if currentValue != transition.From {
		return snapshot, TransitionResult{Reason: TransitionReasonCurrentValueMismatch, CurrentValue: currentValue}
	}

	if transition.To == 0 {
		if currentIndex >= 0 {
			normalized.Flags = append(normalized.Flags[:currentIndex], normalized.Flags[currentIndex+1:]...)
		}
		return normalizeSnapshot(normalized), TransitionResult{Applied: true, CurrentValue: currentValue}
	}
	updated := Flag{Character: transition.Character, QuestRef: transition.QuestRef, Name: transition.Flag, Value: transition.To}
	if currentIndex >= 0 {
		normalized.Flags[currentIndex] = updated
	} else {
		normalized.Flags = append(normalized.Flags, updated)
	}
	return normalizeSnapshot(normalized), TransitionResult{Applied: true, CurrentValue: currentValue}
}

// RemoveCharacterFlags drops every flag owned by one exact character name and
// returns the flags it removed in canonical order. The removed slice is empty
// when the character owns none; the returned snapshot is then the normalized
// input and callers should skip the write. Flags are keyed by character name
// only, so matching is exact and case-sensitive. A name that can never own a
// flag (see validCharacterName) is not an error: there is nothing to remove.
// An invalid input snapshot fails closed with ErrInvalidSnapshot.
func RemoveCharacterFlags(snapshot Snapshot, character string) (Snapshot, []Flag, error) {
	character = strings.TrimSpace(character)
	normalized := normalizeSnapshot(snapshot)
	if err := validateSnapshot(normalized); err != nil {
		return Snapshot{}, nil, err
	}
	if !validCharacterName(character) {
		return normalized, nil, nil
	}
	kept := make([]Flag, 0, len(normalized.Flags))
	removed := make([]Flag, 0)
	for _, flag := range normalized.Flags {
		if flag.Character == character {
			removed = append(removed, flag)
			continue
		}
		kept = append(kept, flag)
	}
	if len(removed) == 0 {
		return normalized, nil, nil
	}
	return normalizeSnapshot(Snapshot{Flags: kept}), removed, nil
}

// PutFlags upserts the supplied flags, replacing any existing flag with the
// same character, quest ref and name. It is the inverse of
// RemoveCharacterFlags, used to put removed flags back. Invalid or zero-valued
// flags fail closed with ErrInvalidSnapshot.
func PutFlags(snapshot Snapshot, flags []Flag) (Snapshot, error) {
	normalized := normalizeSnapshot(snapshot)
	if err := validateSnapshot(normalized); err != nil {
		return Snapshot{}, err
	}
	replacing := make(map[string]struct{}, len(flags))
	incoming := make([]Flag, 0, len(flags))
	for _, flag := range flags {
		flag = normalizeFlag(flag)
		if !validFlag(flag) {
			return Snapshot{}, ErrInvalidSnapshot
		}
		replacing[flagKey(flag.Character, flag.QuestRef, flag.Name)] = struct{}{}
		incoming = append(incoming, flag)
	}
	merged := make([]Flag, 0, len(normalized.Flags)+len(incoming))
	for _, flag := range normalized.Flags {
		if _, ok := replacing[flagKey(flag.Character, flag.QuestRef, flag.Name)]; ok {
			continue
		}
		merged = append(merged, flag)
	}
	merged = append(merged, incoming...)
	next := normalizeSnapshot(Snapshot{Flags: merged})
	if err := validateSnapshot(next); err != nil {
		return Snapshot{}, err
	}
	return next, nil
}

// CharacterSnapshotFor validates the supplied snapshot and returns the
// canonical non-zero flags for one exact character name.
func CharacterSnapshotFor(snapshot Snapshot, character string) (CharacterSnapshot, bool, error) {
	character = strings.TrimSpace(character)
	if !validCharacterName(character) {
		return CharacterSnapshot{}, false, ErrInvalidSnapshot
	}
	normalized := normalizeSnapshot(snapshot)
	if err := validateSnapshot(normalized); err != nil {
		return CharacterSnapshot{}, false, err
	}
	flags := make([]FlagSnapshot, 0)
	for _, flag := range normalized.Flags {
		if flag.Character != character {
			continue
		}
		flags = append(flags, FlagSnapshot{QuestRef: flag.QuestRef, Name: flag.Name, Value: flag.Value})
	}
	if len(flags) == 0 {
		return CharacterSnapshot{}, false, nil
	}
	return CharacterSnapshot{Character: character, Flags: flags}, true, nil
}

// QuestSnapshotFor validates the supplied snapshot and returns the canonical
// non-zero flags for one exact quest ref, grouped by character in snapshot
// order.
func QuestSnapshotFor(snapshot Snapshot, questRef string) (QuestSnapshot, bool, error) {
	questRef = strings.TrimSpace(questRef)
	if !validQuestRef(questRef) {
		return QuestSnapshot{}, false, ErrInvalidSnapshot
	}
	normalized := normalizeSnapshot(snapshot)
	if err := validateSnapshot(normalized); err != nil {
		return QuestSnapshot{}, false, err
	}
	characters := make([]CharacterSnapshot, 0)
	currentCharacter := ""
	var currentFlags []FlagSnapshot
	flagCount := 0
	flush := func() {
		if currentCharacter == "" {
			return
		}
		characters = append(characters, CharacterSnapshot{Character: currentCharacter, Flags: currentFlags})
		currentCharacter = ""
		currentFlags = nil
	}
	for _, flag := range normalized.Flags {
		if flag.QuestRef != questRef {
			continue
		}
		if flag.Character != currentCharacter {
			flush()
			currentCharacter = flag.Character
			currentFlags = make([]FlagSnapshot, 0)
		}
		currentFlags = append(currentFlags, FlagSnapshot{QuestRef: flag.QuestRef, Name: flag.Name, Value: flag.Value})
		flagCount++
	}
	flush()
	if flagCount == 0 {
		return QuestSnapshot{}, false, nil
	}
	return QuestSnapshot{QuestRef: questRef, FlagCount: flagCount, Characters: characters}, true, nil
}

// ExactFlag validates the supplied snapshot and returns one exact canonical
// non-zero flag row.
func ExactFlag(snapshot Snapshot, character string, questRef string, name string) (Flag, bool, error) {
	character = strings.TrimSpace(character)
	questRef = strings.TrimSpace(questRef)
	name = strings.TrimSpace(name)
	if !validCharacterName(character) || !validQuestRef(questRef) || !validFlagName(name) {
		return Flag{}, false, ErrInvalidSnapshot
	}
	normalized := normalizeSnapshot(snapshot)
	if err := validateSnapshot(normalized); err != nil {
		return Flag{}, false, err
	}
	for _, flag := range normalized.Flags {
		if flag.Character == character && flag.QuestRef == questRef && flag.Name == name {
			return flag, true, nil
		}
	}
	return Flag{}, false, nil
}

func (s *FileStore) Load() (Snapshot, error) {
	if s == nil || s.path == "" {
		return Snapshot{}, ErrStorePathRequired
	}
	if err := rejectCommittedSnapshotSymlink(s.path); err != nil {
		return Snapshot{}, err
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Snapshot{}, ErrSnapshotNotFound
		}
		return Snapshot{}, fmt.Errorf("read quest state snapshot: %w", err)
	}
	if !utf8.Valid(raw) {
		return Snapshot{}, fmt.Errorf("%w: decode quest state snapshot: invalid utf-8", ErrInvalidSnapshot)
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return Snapshot{}, fmt.Errorf("%w: decode quest state snapshot: null root", ErrInvalidSnapshot)
	}

	var rawSnapshot struct {
		Flags json.RawMessage `json:"flags"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rawSnapshot); err != nil {
		return Snapshot{}, fmt.Errorf("%w: decode quest state snapshot: %v", ErrInvalidSnapshot, err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Snapshot{}, fmt.Errorf("%w: trailing quest state snapshot content", ErrInvalidSnapshot)
	}
	var snapshot Snapshot
	if rawSnapshot.Flags != nil {
		if bytes.Equal(bytes.TrimSpace(rawSnapshot.Flags), []byte("null")) {
			return Snapshot{}, fmt.Errorf("%w: decode quest state snapshot: null flags collection", ErrInvalidSnapshot)
		}
		collectionDecoder := json.NewDecoder(bytes.NewReader(rawSnapshot.Flags))
		collectionDecoder.DisallowUnknownFields()
		if err := collectionDecoder.Decode(&snapshot.Flags); err != nil {
			return Snapshot{}, fmt.Errorf("%w: decode quest state snapshot: %v", ErrInvalidSnapshot, err)
		}
		if err := collectionDecoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			return Snapshot{}, fmt.Errorf("%w: trailing quest state flags content", ErrInvalidSnapshot)
		}
	}
	normalized := normalizeSnapshot(snapshot)
	if err := validateSnapshot(normalized); err != nil {
		return Snapshot{}, fmt.Errorf("%w: validate quest state snapshot", err)
	}
	return normalized, nil
}

func (s *FileStore) Validate() (SnapshotSummary, error) {
	if s == nil || s.path == "" {
		return SnapshotSummary{}, ErrStorePathRequired
	}
	summary := SnapshotSummary{Characters: []string{}, QuestRefs: []string{}, FlagKeys: []string{}}
	snapshot, err := s.Load()
	if err != nil {
		if !errors.Is(err, ErrSnapshotNotFound) {
			return SnapshotSummary{}, err
		}
	} else {
		summary = summarizeSnapshot(snapshot)
	}
	crashTempFiles, err := s.crashTempFiles()
	if err != nil {
		return SnapshotSummary{}, err
	}
	summary.CrashTempCount = len(crashTempFiles)
	summary.CrashTempFiles = crashTempFiles
	if err := s.validateActiveBackupManifest(); err != nil {
		return SnapshotSummary{}, err
	}
	return summary, nil
}

func (s *FileStore) CleanupCrashTempFiles() (SnapshotSummary, error) {
	if s == nil || s.path == "" {
		return SnapshotSummary{}, ErrStorePathRequired
	}
	if _, err := s.Validate(); err != nil {
		return SnapshotSummary{}, err
	}
	crashTempFiles, err := s.crashTempFiles()
	if err != nil {
		return SnapshotSummary{}, err
	}
	if len(crashTempFiles) == 0 {
		return s.Validate()
	}
	storeDir := filepath.Dir(s.path)
	for _, filename := range crashTempFiles {
		if err := os.Remove(filepath.Join(storeDir, filename)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return SnapshotSummary{}, fmt.Errorf("remove quest state crash temp file %q: %w", filename, err)
		}
	}
	if err := s.syncStoreDir(storeDir); err != nil {
		return SnapshotSummary{}, fmt.Errorf("sync quest state store dir after crash temp cleanup: %w", err)
	}
	return s.Validate()
}

func (s *FileStore) ApplyTransition(transition Transition) (TransitionApplyResult, error) {
	if s == nil || s.path == "" {
		return TransitionApplyResult{}, ErrStorePathRequired
	}
	current, err := s.Load()
	if err != nil {
		if !errors.Is(err, ErrSnapshotNotFound) {
			return TransitionApplyResult{}, err
		}
		current = Snapshot{Flags: []Flag{}}
	}
	normalizedTransition := normalizeTransition(transition)
	next, result := ApplyTransition(current, normalizedTransition)
	applyResult := TransitionApplyResult{
		Transition: normalizedTransition,
		Result:     result,
	}
	if !result.Applied {
		applyResult.Summary = summarizeSnapshot(current)
		return applyResult, nil
	}
	if err := s.Save(next); err != nil {
		return TransitionApplyResult{}, err
	}
	applyResult.Summary = summarizeSnapshot(next)
	return applyResult, nil
}

func (s *FileStore) PreviewTransition(transition Transition) (TransitionApplyResult, error) {
	if s == nil || s.path == "" {
		return TransitionApplyResult{}, ErrStorePathRequired
	}
	current, err := s.Load()
	if err != nil {
		if !errors.Is(err, ErrSnapshotNotFound) {
			return TransitionApplyResult{}, err
		}
		current = Snapshot{Flags: []Flag{}}
	}
	normalizedTransition := normalizeTransition(transition)
	next, result := ApplyTransition(current, normalizedTransition)
	applyResult := TransitionApplyResult{
		Transition: normalizedTransition,
		Result:     result,
	}
	if !result.Applied {
		applyResult.Summary = summarizeSnapshot(current)
		return applyResult, nil
	}
	applyResult.Summary = summarizeSnapshot(next)
	return applyResult, nil
}

func (s *FileStore) Overview() (Overview, error) {
	if s == nil || s.path == "" {
		return Overview{}, ErrStorePathRequired
	}
	snapshot, err := s.Load()
	if err != nil {
		if !errors.Is(err, ErrSnapshotNotFound) {
			return Overview{}, err
		}
		snapshot = Snapshot{Flags: []Flag{}}
	}
	return OverviewSnapshot(snapshot)
}

func summarizeSnapshot(snapshot Snapshot) SnapshotSummary {
	charactersSeen := make(map[string]struct{})
	questRefsSeen := make(map[string]struct{})
	summary := SnapshotSummary{
		FlagCount:  len(snapshot.Flags),
		Characters: []string{},
		QuestRefs:  []string{},
		FlagKeys:   make([]string, 0, len(snapshot.Flags)),
	}
	for _, flag := range normalizeSnapshot(snapshot).Flags {
		summary.FlagKeys = append(summary.FlagKeys, flag.Character+":"+flag.QuestRef+":"+flag.Name)
		charactersSeen[flag.Character] = struct{}{}
		questRefsSeen[flag.QuestRef] = struct{}{}
	}
	for character := range charactersSeen {
		summary.Characters = append(summary.Characters, character)
	}
	sort.Strings(summary.Characters)
	for questRef := range questRefsSeen {
		summary.QuestRefs = append(summary.QuestRefs, questRef)
	}
	sort.Strings(summary.QuestRefs)
	return summary
}

func (s *FileStore) crashTempFiles() ([]string, error) {
	return crashTempFilesInDir(filepath.Dir(s.path), filepath.Base(s.path))
}

func (s *FileStore) Save(snapshot Snapshot) error {
	if s == nil || s.path == "" {
		return ErrStorePathRequired
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create quest state store dir: %w", err)
	}
	normalized := normalizeSnapshot(snapshot)
	if err := validateSnapshot(normalized); err != nil {
		return fmt.Errorf("%w: validate quest state snapshot", err)
	}
	raw, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return fmt.Errorf("encode quest state snapshot: %w", err)
	}
	raw = append(raw, '\n')

	temp, err := os.CreateTemp(filepath.Dir(s.path), ".quest-state-*.json")
	if err != nil {
		return fmt.Errorf("create quest state temp file: %w", err)
	}
	defer func() {
		_ = temp.Close()
		_ = os.Remove(temp.Name())
	}()
	if _, err := temp.Write(raw); err != nil {
		return fmt.Errorf("write quest state snapshot: %w", err)
	}
	if err := s.syncFile(temp); err != nil {
		return fmt.Errorf("sync quest state temp file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close quest state temp file: %w", err)
	}
	storeDir := filepath.Dir(s.path)
	if err := os.Rename(temp.Name(), s.path); err != nil {
		return fmt.Errorf("commit quest state snapshot: %w", err)
	}
	if err := removeBackupManifest(storeDir); err != nil {
		return fmt.Errorf("remove stale quest state backup manifest: %w", err)
	}
	if err := s.syncStoreDir(storeDir); err != nil {
		return fmt.Errorf("sync quest state store dir: %w", err)
	}
	return nil
}

func normalizeSnapshot(snapshot Snapshot) Snapshot {
	normalized := Snapshot{Flags: cloneFlags(snapshot.Flags)}
	if normalized.Flags == nil {
		normalized.Flags = []Flag{}
	}
	for i := range normalized.Flags {
		normalized.Flags[i] = normalizeFlag(normalized.Flags[i])
	}
	sort.Slice(normalized.Flags, func(i int, j int) bool {
		if normalized.Flags[i].Character == normalized.Flags[j].Character {
			if normalized.Flags[i].QuestRef == normalized.Flags[j].QuestRef {
				return normalized.Flags[i].Name < normalized.Flags[j].Name
			}
			return normalized.Flags[i].QuestRef < normalized.Flags[j].QuestRef
		}
		return normalized.Flags[i].Character < normalized.Flags[j].Character
	})
	return normalized
}

func normalizeFlag(flag Flag) Flag {
	flag.Character = strings.TrimSpace(flag.Character)
	flag.QuestRef = strings.TrimSpace(flag.QuestRef)
	flag.Name = strings.TrimSpace(flag.Name)
	return flag
}

func normalizeTransition(transition Transition) Transition {
	transition.Character = strings.TrimSpace(transition.Character)
	transition.QuestRef = strings.TrimSpace(transition.QuestRef)
	transition.Flag = strings.TrimSpace(transition.Flag)
	return transition
}

func validateSnapshot(snapshot Snapshot) error {
	seen := make(map[string]struct{}, len(snapshot.Flags))
	for _, flag := range snapshot.Flags {
		flag = normalizeFlag(flag)
		if !validFlag(flag) {
			return ErrInvalidSnapshot
		}
		key := flagKey(flag.Character, flag.QuestRef, flag.Name)
		if _, ok := seen[key]; ok {
			return ErrInvalidSnapshot
		}
		seen[key] = struct{}{}
	}
	return nil
}

func validFlag(flag Flag) bool {
	return validCharacterName(flag.Character) && validQuestRef(flag.QuestRef) && validFlagName(flag.Name) && flag.Value != 0
}

func validTransition(transition Transition) bool {
	return validCharacterName(transition.Character) && validQuestRef(transition.QuestRef) && validFlagName(transition.Flag)
}

func validCharacterName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || strings.ContainsRune(name, '\x00') {
		return false
	}
	for _, r := range name {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			continue
		}
		return false
	}
	return true
}

func validQuestRef(ref string) bool {
	ref = strings.TrimSpace(ref)
	parts := strings.Split(ref, ":")
	if len(parts) != 2 || parts[0] != "quest" {
		return false
	}
	return validLowerSnakeSegment(parts[1])
}

func ValidQuestRef(ref string) bool {
	return validQuestRef(ref)
}

func ValidCharacterName(name string) bool {
	return validCharacterName(name)
}

func validFlagName(name string) bool {
	return validLowerSnakeSegment(strings.TrimSpace(name))
}

func ValidFlagName(name string) bool {
	return validFlagName(name)
}

func validLowerSnakeSegment(segment string) bool {
	if segment == "" || !utf8.ValidString(segment) || strings.ContainsRune(segment, '\x00') {
		return false
	}
	first := segment[0]
	if first < 'a' || first > 'z' {
		return false
	}
	for i := 1; i < len(segment); i++ {
		c := segment[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' {
			continue
		}
		return false
	}
	return true
}

func cloneFlags(flags []Flag) []Flag {
	if len(flags) == 0 {
		return nil
	}
	cloned := make([]Flag, len(flags))
	copy(cloned, flags)
	return cloned
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func flagKey(character string, questRef string, name string) string {
	return strings.TrimSpace(character) + "\x00" + strings.TrimSpace(questRef) + "\x00" + strings.TrimSpace(name)
}

func rejectCommittedSnapshotSymlink(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat quest state snapshot: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: quest state snapshot %q is a symlink", ErrInvalidSnapshot, filepath.Base(path))
	}
	return nil
}

var syncStoreDir = syncDir

func syncDir(path string) error {
	if durableSyncDisabledForTest {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
