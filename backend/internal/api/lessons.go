package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/brightville/backend-go/internal/apierr"
	"github.com/frankandreas/brightville/backend-go/internal/auth"
	"github.com/frankandreas/brightville/backend-go/internal/dates"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/grammar"
	"github.com/frankandreas/brightville/backend-go/internal/listen"
	"github.com/frankandreas/brightville/backend-go/internal/reading"
	"github.com/frankandreas/brightville/backend-go/internal/school"
	"github.com/frankandreas/brightville/backend-go/internal/speak"
	"github.com/frankandreas/brightville/backend-go/internal/vocab"
	"github.com/frankandreas/brightville/backend-go/internal/writing"
)

// lessonRefused is what a refusal of a lesson answers: the status statusOf gives its code, with the code; anything else is
// no refusal (an error 500).
func lessonRefused(ctx context.Context, doing string, err error, statusOf func(code string) int) error {
	var refusal *game.Refused
	if errors.As(err, &refusal) {
		return apierr.New(statusOf(refusal.Code), refusal.Code, nil)
	}
	return apierr.Failed(ctx, doing, err)
}

func unprocessable(string) int { return http.StatusUnprocessableEntity }

type lessonOutput[S any] struct{ Body S }

// readRoutes adds the two reads of a lesson: its state for the child (with the keys of the results the server has, which a
// device lets go), and for a parent the state of a child (without them; reading it marks nothing).
func readRoutes[S any](s *server, name string, get func(ctx context.Context, id int64, seen bool) (S, error)) {
	register(s, s.behind(huma.Operation{
		OperationID: name, Method: http.MethodGet, Path: "/api/" + name,
	}, false), func(ctx context.Context, _ *struct{}) (*lessonOutput[S], error) {
		state, err := get(ctx, int64(auth.PersonFrom(ctx).ID), true)
		if err != nil {
			return nil, apierr.Failed(ctx, "the "+name, err)
		}
		return &lessonOutput[S]{state}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "player-" + name, Method: http.MethodGet, Path: "/api/players/{person_id}/" + name,
	}, true), func(ctx context.Context, in *PlayerPath) (*lessonOutput[S], error) {
		if err := s.knownPlayer(ctx, in.PersonID); err != nil {
			return nil, err
		}
		state, err := get(ctx, in.PersonID, false)
		if err != nil {
			return nil, apierr.Failed(ctx, "the "+name, err)
		}
		return &lessonOutput[S]{state}, nil
	})
}

type resultsInput[B any] struct{ Body B }

// lessonRoutes adds a lesson's reads, and `POST /api/<name>/results`: what the body holds is recorded, and the answer is the
// child's state.
func lessonRoutes[S, B any](
	s *server, name string,
	get func(ctx context.Context, id int64, seen bool) (S, error),
	record func(ctx context.Context, id int64, body *B) error,
) {
	readRoutes(s, name, get)
	register(s, s.behind(huma.Operation{
		OperationID: name + "-results", Method: http.MethodPost, Path: "/api/" + name + "/results",
	}, false), func(ctx context.Context, in *resultsInput[B]) (*lessonOutput[S], error) {
		id := int64(auth.PersonFrom(ctx).ID)
		if err := record(ctx, id, &in.Body); err != nil {
			return nil, apierr.Failed(ctx, "the "+name, err)
		}
		state, err := get(ctx, id, true)
		if err != nil {
			return nil, apierr.Failed(ctx, "the "+name, err)
		}
		return &lessonOutput[S]{state}, nil
	})
}

// The bodies of the results: the limits are Pydantic's (main.py), at every depth.

type vocabAnswerBody struct {
	Word  string `json:"word" minLength:"1" maxLength:"200"`
	Right bool   `json:"right"`
}

type vocabResultsBody struct {
	Key     string            `json:"key" minLength:"1" maxLength:"64"`
	Lang    string            `json:"lang" enum:"en,fr"`
	Answers []vocabAnswerBody `json:"answers" maxItems:"100"`
}

type listenAnswerBody struct {
	Scene string `json:"scene" minLength:"1" maxLength:"200"`
	Right bool   `json:"right"`
}

type listenResultsBody struct {
	Key     string             `json:"key" minLength:"1" maxLength:"64"`
	Lang    string             `json:"lang" enum:"en,fr"`
	Answers []listenAnswerBody `json:"answers" maxItems:"20"`
}

type speakAnswerBody struct {
	Item  string `json:"item" minLength:"1" maxLength:"200"`
	Right bool   `json:"right"`
}

type speakResultsBody struct {
	Key     string            `json:"key" minLength:"1" maxLength:"64"`
	Lang    string            `json:"lang" enum:"en,fr"`
	Answers []speakAnswerBody `json:"answers" maxItems:"20"`
}

type grammarAnswerBody struct {
	Item  string `json:"item" minLength:"1" maxLength:"120"`
	Right bool   `json:"right"`
}

type grammarResultsBody struct {
	Key     string              `json:"key" minLength:"1" maxLength:"64"`
	Lang    string              `json:"lang" enum:"en,fr"`
	Answers []grammarAnswerBody `json:"answers" maxItems:"40"`
}

type readingAnswerBody struct {
	Text  string `json:"text" minLength:"1" maxLength:"120"`
	Right int64  `json:"right" minimum:"0" maximum:"4"`
}

type readingResultsBody struct {
	Key     string              `json:"key" minLength:"1" maxLength:"64"`
	Lang    string              `json:"lang" enum:"en,fr"`
	Answers []readingAnswerBody `json:"answers" maxItems:"5"`
}

type datesAnswerBody struct {
	Kind  string `json:"kind" minLength:"1" maxLength:"40"`
	Right bool   `json:"right"`
}

type datesResultsBody struct {
	Key     string            `json:"key" minLength:"1" maxLength:"64"`
	Lang    string            `json:"lang" enum:"en,fr"`
	Answers []datesAnswerBody `json:"answers" maxItems:"40"`
}

type vocabWordBody struct {
	// Checked again after trimming (vocab.Check), to answer "too-long" / "empty" in words
	De      string `json:"de" maxLength:"200"`
	Foreign string `json:"foreign" maxLength:"200"`
}

type vocabListBody struct {
	Lang  string          `json:"lang" enum:"en,fr"`
	Name  string          `json:"name" maxLength:"200"`
	Words []vocabWordBody `json:"words" maxItems:"200"`
}

type vocabListInput struct{ Body vocabListBody }

type VocabListPath struct {
	ListID int64 `path:"list_id"`
}

type vocabUpdateInput struct {
	VocabListPath
	Body vocabListBody
}

type vocabListOutput struct{ Body vocab.VocabList }

func vocabStatus(code string) int {
	if code == "unknown" {
		return http.StatusNotFound
	}
	return http.StatusUnprocessableEntity
}

func vocabWords(in []vocabWordBody) []vocab.VocabWord {
	words := make([]vocab.VocabWord, 0, len(in))
	for _, w := range in {
		words = append(words, vocab.VocabWord{De: w.De, Foreign: w.Foreign})
	}
	return words
}

// shortText is a text of at most 60 characters: a list's item has no tag of its own.
type shortText string

func (shortText) Schema(huma.Registry) *huma.Schema {
	most := 60
	return &huma.Schema{Type: huma.TypeString, MaxLength: &most}
}

type writeBody struct {
	Key   string `json:"key" minLength:"1" maxLength:"64"`
	Glyph string `json:"glyph" minLength:"1" maxLength:"2"`
	Level int64  `json:"level" minimum:"1" maximum:"4"`
	Clean bool   `json:"clean"`
}

type writesInput struct {
	Body struct {
		Writes []writeBody `json:"writes" maxItems:"50"`
	}
}

// introducedKey is the key the page from before sends: not used, but at most 64 characters and no null.
type introducedKey struct{ leftOutText }

func (introducedKey) Schema(huma.Registry) *huma.Schema {
	most := 64
	return &huma.Schema{Type: huma.TypeString, MaxLength: &most}
}

type introducedInput struct {
	Body struct {
		Glyph string `json:"glyph" minLength:"1" maxLength:"2"`
		// Sent by the page from before; meeting a letter twice is meeting it once
		Key introducedKey `json:"key,omitempty" required:"false"`
		// The device's day, when the letter was met while the server was away (null is none)
		Day *string `json:"day,omitempty" nullable:"true" maxLength:"10"`
	}
}

type textsInput struct {
	PlayerPath
	Body struct {
		// Checked again after trimming (writing.Check); the list's length too, to answer "too-many" in words
		Texts []shortText `json:"texts" maxItems:"100"`
	}
}

type stepInput struct {
	PlayerPath
	Body struct {
		// Checked by school.SetStep, to answer "unknown" / "bad_step" in words
		Ladder string `json:"ladder" maxLength:"20"`
		// Strict: true or 2.5 is no step
		Step int64 `json:"step"`
	}
}

// schoolBody is a visit's answers, one optional field per ladder of shared/ladders.json: the School sends Zählen and Rechnen,
// the other learning buildings one each. A new ladder needs no change here: the schema is made from the file.
type schoolBody struct {
	Key     string
	Ladders map[string]*school.Result
}

func (b *schoolBody) UnmarshalJSON(raw []byte) error {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return err
	}
	b.Ladders = map[string]*school.Result{}
	for name, value := range members {
		if name == "key" {
			if err := json.Unmarshal(value, &b.Key); err != nil {
				return err
			}
			continue
		}
		if string(value) == "null" {
			continue
		}
		// Huma lets a null inside a nullable object pass: both fields are needed, and neither is null
		var result struct {
			Step    *int64  `json:"step"`
			Results *[]bool `json:"results"`
		}
		if err := json.Unmarshal(value, &result); err != nil {
			return err
		}
		if result.Step == nil || result.Results == nil {
			return fmt.Errorf("the result of %s needs its step and its results", name)
		}
		b.Ladders[name] = &school.Result{Step: *result.Step, Results: *result.Results}
	}
	return nil
}

type schoolResultsInput struct{ Body schoolBody }

// schoolResultsSchema is what the School's results are: a key, and a result (or null) for each ladder of the file; a ladder this
// server doesn't know (a newer page during an update) is refused: the device keeps the result and sends it again later,
// instead of the server taking its key and dropping the answers.
func (s *server) schoolResultsSchema() *huma.Schema {
	one, six, ten, most, least := 1.0, 6.0, 10, 64, 1
	ladder := &huma.Schema{
		Type: huma.TypeObject, Nullable: true, AdditionalProperties: false,
		Required: []string{"step", "results"},
		Properties: map[string]*huma.Schema{
			"step": {Type: huma.TypeInteger, Minimum: &one, Maximum: &six},
			// First try right or not, per answered task; a visit has five tasks
			"results": {Type: huma.TypeArray, MaxItems: &ten, Items: &huma.Schema{Type: huma.TypeBoolean}},
		},
	}
	schema := &huma.Schema{
		Type: huma.TypeObject, AdditionalProperties: false, Required: []string{"key"},
		Extensions: map[string]any{refuseUnknown: true},
		Properties: map[string]*huma.Schema{"key": {Type: huma.TypeString, MinLength: &least, MaxLength: &most}},
	}
	for _, l := range s.Shared.Ladders {
		schema.Properties[l.ID] = ladder
	}
	return schema
}

// registerLessons adds the lessons: Schreiben, the School's ladders, and the Oberstufe's rooms.
func (s *server) registerLessons() {
	s.registerWriting()
	s.registerSchool()

	lessonRoutes(s, "vocab", s.vocab.State, func(ctx context.Context, id int64, in *vocabResultsBody) error {
		answers := make([]vocab.Answer, 0, len(in.Answers))
		for _, a := range in.Answers {
			answers = append(answers, vocab.Answer{Word: a.Word, Right: a.Right})
		}
		return s.vocab.Record(ctx, id, in.Key, in.Lang, answers)
	})
	s.registerVocabLists()

	lessonRoutes(s, "listen", s.listen.State, func(ctx context.Context, id int64, in *listenResultsBody) error {
		answers := make([]listen.Answer, 0, len(in.Answers))
		for _, a := range in.Answers {
			answers = append(answers, listen.Answer{Scene: a.Scene, Right: a.Right})
		}
		return s.listen.Record(ctx, id, in.Key, in.Lang, answers)
	})
	lessonRoutes(s, "speak", s.speak.State, func(ctx context.Context, id int64, in *speakResultsBody) error {
		answers := make([]speak.Answer, 0, len(in.Answers))
		for _, a := range in.Answers {
			answers = append(answers, speak.Answer{Item: a.Item, Right: a.Right})
		}
		return s.speak.Record(ctx, id, in.Key, in.Lang, answers)
	})
	lessonRoutes(s, "grammar", s.grammar.State, func(ctx context.Context, id int64, in *grammarResultsBody) error {
		answers := make([]grammar.Answer, 0, len(in.Answers))
		for _, a := range in.Answers {
			answers = append(answers, grammar.Answer{Item: a.Item, Right: a.Right})
		}
		return s.grammar.Record(ctx, id, in.Key, in.Lang, answers)
	})
	lessonRoutes(s, "reading", s.reading.State, func(ctx context.Context, id int64, in *readingResultsBody) error {
		answers := make([]reading.Answer, 0, len(in.Answers))
		for _, a := range in.Answers {
			answers = append(answers, reading.Answer{Text: a.Text, Right: a.Right})
		}
		return s.reading.Record(ctx, id, in.Key, in.Lang, answers)
	})
	lessonRoutes(s, "dates", s.dates.State, func(ctx context.Context, id int64, in *datesResultsBody) error {
		answers := make([]dates.Answer, 0, len(in.Answers))
		for _, a := range in.Answers {
			answers = append(answers, dates.Answer{Kind: a.Kind, Right: a.Right})
		}
		return s.dates.Record(ctx, id, in.Key, in.Lang, answers)
	})
}

func (s *server) registerWriting() {
	state := func(ctx context.Context, id int64, _ bool) (writing.WritingState, error) {
		return s.writing.State(ctx, id)
	}
	readRoutes(s, "writing", state)

	register(s, s.behind(huma.Operation{
		OperationID: "writing-writes", Method: http.MethodPost, Path: "/api/writing/writes",
	}, false), func(ctx context.Context, in *writesInput) (*lessonOutput[writing.WritingState], error) {
		id := int64(auth.PersonFrom(ctx).ID)
		writes := make([]writing.Write, 0, len(in.Body.Writes))
		for _, w := range in.Body.Writes {
			writes = append(writes, writing.Write{Key: w.Key, Glyph: w.Glyph, Level: w.Level, Clean: w.Clean})
		}
		if err := s.writing.Record(ctx, id, writes); err != nil {
			return nil, apierr.Failed(ctx, "the writes", err)
		}
		now, err := state(ctx, id, true)
		if err != nil {
			return nil, apierr.Failed(ctx, "the writing", err)
		}
		return &lessonOutput[writing.WritingState]{now}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "writing-introduced", Method: http.MethodPost, Path: "/api/writing/introduced",
	}, false), func(ctx context.Context, in *introducedInput) (*lessonOutput[writing.WritingState], error) {
		id := int64(auth.PersonFrom(ctx).ID)
		if err := s.writing.Introduce(ctx, id, in.Body.Glyph, in.Body.Day); err != nil {
			return nil, lessonRefused(ctx, "the letter", err, func(code string) int {
				if code == "unknown" {
					return http.StatusNotFound
				}
				return http.StatusConflict
			})
		}
		now, err := state(ctx, id, true)
		if err != nil {
			return nil, apierr.Failed(ctx, "the writing", err)
		}
		return &lessonOutput[writing.WritingState]{now}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "player-writing-texts", Method: http.MethodPut, Path: "/api/players/{person_id}/writing/texts",
	}, true), func(ctx context.Context, in *textsInput) (*lessonOutput[writing.WritingState], error) {
		if err := s.knownPlayer(ctx, in.PersonID); err != nil {
			return nil, err
		}
		texts := make([]string, 0, len(in.Body.Texts))
		for _, t := range in.Body.Texts {
			texts = append(texts, string(t))
		}
		if err := s.writing.SetTexts(ctx, in.PersonID, texts); err != nil {
			return nil, lessonRefused(ctx, "the texts", err, unprocessable)
		}
		now, err := state(ctx, in.PersonID, true)
		if err != nil {
			return nil, apierr.Failed(ctx, "the writing", err)
		}
		return &lessonOutput[writing.WritingState]{now}, nil
	})
}

func (s *server) registerSchool() {
	readRoutes(s, "school", s.school.State)

	register(s, s.behind(huma.Operation{
		OperationID: "school-results", Method: http.MethodPost, Path: "/api/school/results",
		RequestBody: &huma.RequestBody{
			Required: true,
			Content:  map[string]*huma.MediaType{"application/json": {Schema: s.schoolResultsSchema()}},
		},
	}, false), func(ctx context.Context, in *schoolResultsInput) (*lessonOutput[map[string]any], error) {
		id := int64(auth.PersonFrom(ctx).ID)
		if err := s.school.Record(ctx, id, in.Body.Key, in.Body.Ladders); err != nil {
			return nil, apierr.Failed(ctx, "the school", err)
		}
		now, err := s.school.State(ctx, id, true)
		if err != nil {
			return nil, apierr.Failed(ctx, "the school", err)
		}
		return &lessonOutput[map[string]any]{now}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "player-school-step", Method: http.MethodPut, Path: "/api/players/{person_id}/school",
	}, true), func(ctx context.Context, in *stepInput) (*lessonOutput[map[string]any], error) {
		if err := s.knownPlayer(ctx, in.PersonID); err != nil {
			return nil, err
		}
		if err := s.school.SetStep(ctx, in.PersonID, in.Body.Ladder, in.Body.Step); err != nil {
			return nil, lessonRefused(ctx, "the ladder", err, unprocessable)
		}
		now, err := s.school.State(ctx, in.PersonID, true)
		if err != nil {
			return nil, apierr.Failed(ctx, "the school", err)
		}
		return &lessonOutput[map[string]any]{now}, nil
	})
}

// registerVocabLists adds his lists: made, changed and deleted.
func (s *server) registerVocabLists() {
	register(s, s.behind(huma.Operation{
		OperationID: "vocab-create", Method: http.MethodPost, Path: "/api/vocab/lists",
	}, false), func(ctx context.Context, in *vocabListInput) (*vocabListOutput, error) {
		made, err := s.vocab.Create(ctx, int64(auth.PersonFrom(ctx).ID), in.Body.Lang, in.Body.Name, vocabWords(in.Body.Words))
		if err != nil {
			return nil, lessonRefused(ctx, "the list", err, vocabStatus)
		}
		return &vocabListOutput{made}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "vocab-update", Method: http.MethodPut, Path: "/api/vocab/lists/{list_id}",
	}, false), func(ctx context.Context, in *vocabUpdateInput) (*vocabListOutput, error) {
		made, err := s.vocab.Update(
			ctx, int64(auth.PersonFrom(ctx).ID), in.ListID, in.Body.Lang, in.Body.Name, vocabWords(in.Body.Words))
		if err != nil {
			return nil, lessonRefused(ctx, "the list", err, vocabStatus)
		}
		return &vocabListOutput{made}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "vocab-delete", Method: http.MethodDelete, Path: "/api/vocab/lists/{list_id}",
	}, false), func(ctx context.Context, in *VocabListPath) (*lessonOutput[vocab.VocabState], error) {
		id := int64(auth.PersonFrom(ctx).ID)
		if err := s.vocab.Delete(ctx, id, in.ListID); err != nil {
			return nil, lessonRefused(ctx, "the list", err, vocabStatus)
		}
		// His vocabulary as it is now (the page reads every answer as JSON)
		now, err := s.vocab.State(ctx, id, true)
		if err != nil {
			return nil, apierr.Failed(ctx, "the vocabulary", err)
		}
		return &lessonOutput[vocab.VocabState]{now}, nil
	})
}
