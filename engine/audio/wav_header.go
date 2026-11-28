package audio

// FloatWAVHeader is the 44-byte header of a 48 kHz stereo 32-bit float WAV of frames frames, for a caller that
// writes the frames of a render after it (SDD-026 section 7).
func FloatWAVHeader(frames int64) ([]byte, error) { return wavHeader(frames, true) }
