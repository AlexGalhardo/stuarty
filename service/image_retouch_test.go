package service

import "testing"

func TestUpscaleSizeKeepsTheProportionsOfThePicture(t *testing.T) {
	t.Parallel()

	sizes := []string{"1024x1024", "1536x1024", "1024x1536"}

	for _, c := range []struct {
		w, h int
		want string
	}{
		{128, 96, "1536x1024"},  // landscape
		{96, 128, "1024x1536"},  // portrait: not the first of the largest
		{200, 200, "1024x1536"}, // square: the 1024 square has fewer pixels; ClosestSize ranks w/h, so 2:3 is nearer
	} {
		if got := upscaleSize(c.w, c.h, sizes); got != c.want {
			t.Errorf("upscaleSize(%d, %d) = %q, want %q", c.w, c.h, got, c.want)
		}
	}

	if got := upscaleSize(10, 10, []string{"junk"}); got != "" {
		t.Errorf("no readable size gives %q", got)
	}
}
