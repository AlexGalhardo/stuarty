package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service/providers"
)

// The pieces of the resumable image (SDD-016 section 6.7) that need no provider: what is saved, how it is checked
// when it is read back, and how long a poll waits. The restart itself is tested over the Service, for each provider,
// in web/app/servicetest.

func TestImageResume_TheSavedStateIsCheckedWhenItIsReadBack(t *testing.T) {
	t.Parallel()

	task := func(id string) imageTaskRow { return imageTaskRow{ID: id, At: time.Unix(1, 0)} }
	good := task("9b3c1f0e-1111-4222-8333-444455556666")

	for name, tc := range map[string]struct {
		st    imageResume
		count int
		ok    bool
	}{
		"nothing saved":            {imageResume{}, 1, true},
		"one task":                 {imageResume{Asked: 1, Tasks: []imageTaskRow{good}}, 1, true},
		"one lost, one saved":      {imageResume{Asked: 2, Tasks: []imageTaskRow{good}}, 3, true},
		"more tasks than images":   {imageResume{Asked: 2, Tasks: []imageTaskRow{good, good}}, 1, false},
		"more asked than images":   {imageResume{Asked: 4}, 3, false},
		"fewer asked than tasks":   {imageResume{Asked: 0, Tasks: []imageTaskRow{good}}, 1, false},
		"an id that is a path":     {imageResume{Asked: 1, Tasks: []imageTaskRow{task("../../admin")}}, 1, false},
		"an empty id":              {imageResume{Asked: 1, Tasks: []imageTaskRow{task("")}}, 1, false},
		"an id with a space":       {imageResume{Asked: 1, Tasks: []imageTaskRow{task("a b")}}, 1, false},
		"an address that is huge":  {imageResume{Asked: 1, Tasks: []imageTaskRow{{ID: good.ID, Address: strings.Repeat("a", 4000)}}}, 1, false},
		"a negative number asked":  {imageResume{Asked: -1}, 1, false},
		"a task with a long id":    {imageResume{Asked: 1, Tasks: []imageTaskRow{task(strings.Repeat("a", 600))}}, 1, false},
		"an address that is short": {imageResume{Asked: 1, Tasks: []imageTaskRow{{ID: good.ID, Address: "https://x.test/v1/a"}}}, 1, true},
	} {
		err := checkImageStored(&tc.st, tc.count)
		if (err == nil) != tc.ok {
			t.Errorf("%s: got %v, want ok = %v", name, err, tc.ok)
		}
	}
}

func TestImageResume_TheWaitBetweenPollsIsTheAdaptersAndIsBounded(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		asked    time.Duration
		failures int
		want     time.Duration
	}{
		{0, 0, imagePollDefault},
		{time.Second, 0, time.Second},
		{time.Nanosecond, 0, time.Nanosecond},
		{time.Second, 2, 4 * time.Second},
		{time.Hour, 0, imagePollCeiling},
		{10 * time.Second, 6, imagePollCeiling},
		{0, 1000, imagePollCeiling},
		{-time.Second, 0, imagePollDefault},
	} {
		if got := imagePollWait(tc.asked, tc.failures); got != tc.want {
			t.Errorf("imagePollWait(%v, %d) = %v, want %v", tc.asked, tc.failures, got, tc.want)
		}
	}
}

// What a run saves is merged into the input the job has, so nothing that Prepare wrote is lost, and it holds no key.
func TestImageResume_SavingKeepsTheRestOfTheInputAndStoresOnlyTheTasks(t *testing.T) {
	t.Parallel()

	var saved json.RawMessage

	j := &imageTaskRun{
		run: &JobRun{
			Input: json.RawMessage(
				`{"connection_id":"con_1","provider":"fal","image":{"model":"m","prompt":"p"},"price":{"unit_micros":5}}`,
			),
			SaveInput: func(_ context.Context, in json.RawMessage) error {
				saved = in

				return nil
			},
		},
		st: &imageResume{
			Asked: 2, Tasks: []imageTaskRow{{ID: "r-1:fal-ai/flux", At: time.Unix(100, 0).UTC()}},
		},
	}

	s := &svc{}
	if err := s.saveImageState(context.Background(), j); err != nil {
		t.Fatal(err)
	}

	var doc map[string]json.RawMessage
	if err := json.Unmarshal(saved, &doc); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"connection_id", "provider", "image", "price", "asked", "tasks"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("the saved input lacks %q: %s", key, saved)
		}
	}

	var back imageResume
	if err := json.Unmarshal(saved, &back); err != nil || back.Asked != 2 || len(back.Tasks) != 1 ||
		back.Tasks[0].ID != "r-1:fal-ai/flux" || !back.Tasks[0].At.Equal(time.Unix(100, 0)) {
		t.Errorf("what was saved reads back as %+v (%v)", back, err)
	}

	if string(j.run.Input) != string(saved) {
		t.Error("the run does not carry the input it saved")
	}

	// With no task the member is left out, as an input written by an earlier version has it.
	j.st = &imageResume{Asked: 1}

	if err := s.saveImageState(context.Background(), j); err != nil || strings.Contains(string(saved), `"tasks"`) {
		t.Errorf("a run with no task saved %s (%v)", saved, err)
	}
}

// What a provider answers never says that the price of an image was recorded or that nothing was charged.
func TestImageResume_AProviderCannotAnswerWithTheWordsOfTheProduct(t *testing.T) {
	t.Parallel()

	for _, code := range []string{codeNotResubmitted, codeRefusedBefore} {
		own := &providers.Error{Kind: providers.KindUnavailable, Code: code}
		answer := &providers.Error{Kind: providers.KindUnavailable, Code: code, Status: 500}
		plain := &providers.Error{Kind: providers.KindUnavailable, Status: 500}

		if providerSentence(answer) != providerSentence(plain) || providerHint(answer) != providerHint(plain) {
			t.Errorf("%s: an answer reads %q, %q", code, providerSentence(answer), providerHint(answer))
		}

		if providerSentence(own) == providerSentence(plain) || providerHint(own) == providerHint(plain) {
			t.Errorf("%s: the error of the product has no words of its own", code)
		}
	}
}

// An input written by an earlier version has neither member and reads as nothing asked.
func TestImageResume_AnInputOfAnEarlierVersionReadsAsNothingAsked(t *testing.T) {
	t.Parallel()

	var in generateInput

	raw := `{"connection_id":"c","provider":"fal","image":{"model":"m","prompt":"p","count":1},"price":{},"estimate":{}}`
	if err := json.Unmarshal([]byte(raw), &in); err != nil || in.Asked != 0 || len(in.Tasks) != 0 {
		t.Fatalf("%+v, %v", in, err)
	}

	if err := checkImageStored(&in.imageResume, 1); err != nil {
		t.Errorf("an input with nothing saved is refused: %v", err)
	}
}
