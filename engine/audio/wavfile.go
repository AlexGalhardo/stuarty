package audio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

// WAVFile reads frames of a WAV file at random: the normalized audio of an asset, or the sound of a video decoded
// to 48 kHz stereo. It takes 16-bit PCM and 32-bit float, two channels at 48 kHz, the formats the product writes.
type WAVFile struct {
	f      *os.File
	off    int64
	frames int64
	float  bool
	buf    []byte
}

// OpenWAVFile reads the header of a WAV file and checks the format.
func OpenWAVFile(path string) (*WAVFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	w := &WAVFile{f: f}
	if err := w.parse(); err != nil {
		_ = f.Close()

		return nil, err
	}

	return w, nil
}

func (w *WAVFile) parse() error {
	st, err := w.f.Stat()
	if err != nil {
		return err
	}

	var head [12]byte
	if _, err := io.ReadFull(w.f, head[:]); err != nil || string(head[:4]) != "RIFF" || string(head[8:12]) != "WAVE" {
		return errors.New("audio: the file is not a WAV")
	}

	pos := int64(12)
	format := false

	for pos+8 <= st.Size() {
		var ch [8]byte
		if _, err := w.f.ReadAt(ch[:], pos); err != nil {
			return err
		}

		size := int64(binary.LittleEndian.Uint32(ch[4:]))
		body := pos + 8

		switch string(ch[:4]) {
		case "fmt ":
			var fm [16]byte
			if _, err := w.f.ReadAt(fm[:], body); err != nil {
				return err
			}

			tag := binary.LittleEndian.Uint16(fm[0:])
			channels := binary.LittleEndian.Uint16(fm[2:])
			rate := binary.LittleEndian.Uint32(fm[4:])
			bits := binary.LittleEndian.Uint16(fm[14:])

			switch {
			case channels != 2 || rate != SampleRate:
				return fmt.Errorf(
					"audio: the file is %d channels at %d Hz, not stereo at %d Hz",
					channels,
					rate,
					SampleRate,
				)
			case tag == 1 && bits == 16:
			case tag == 3 && bits == 32:
				w.float = true
			default:
				return fmt.Errorf("audio: the WAV format %d at %d bits is not 16-bit PCM or 32-bit float", tag, bits)
			}

			format = true
		case "data":
			if !format {
				return errors.New("audio: the data of a WAV comes before its format")
			}

			w.off = body

			if size == 0xFFFFFFFF || body+size > st.Size() {
				size = st.Size() - body
			}

			w.frames = size / w.frameBytes()

			return nil
		}

		pos = body + size + size&1
	}

	return errors.New("audio: the WAV has no data")
}

func (w *WAVFile) frameBytes() int64 {
	if w.float {
		return 8
	}

	return 4
}

// Frames is the length of the file in frames.
func (w *WAVFile) Frames() int64 { return w.frames }

// Close closes the file.
func (w *WAVFile) Close() error { return w.f.Close() }

// ReadAt fills l and r with the frames from frame at; what is out of the file is zero.
func (w *WAVFile) ReadAt(at int64, l, r []float32) error {
	for i := range l {
		l[i], r[i] = 0, 0
	}

	first := max(at, 0)
	last := min(at+int64(len(l)), w.frames)

	if first >= last {
		return nil
	}

	n := int(last - first)

	need := n * int(w.frameBytes())
	if cap(w.buf) < need {
		w.buf = make([]byte, need)
	}

	buf := w.buf[:need]
	if _, err := w.f.ReadAt(buf, w.off+first*w.frameBytes()); err != nil && !errors.Is(err, io.EOF) {
		return err
	}

	base := int(first - at)

	for i := range n {
		if w.float {
			l[base+i] = math.Float32frombits(binary.LittleEndian.Uint32(buf[i*8:]))
			r[base+i] = math.Float32frombits(binary.LittleEndian.Uint32(buf[i*8+4:]))

			continue
		}

		l[base+i] = float32(signed16(binary.LittleEndian.Uint16(buf[i*4:]))) / 32768
		r[base+i] = float32(signed16(binary.LittleEndian.Uint16(buf[i*4+2:]))) / 32768
	}

	return nil
}

// RawReader reads frames of a raw 32-bit float stereo file (the render of a mix) as a FrameReader.
func RawReader(f io.ReaderAt, frames int64) FrameReader {
	var buf []byte

	return func(at int64, l, r []float32) error {
		for i := range l {
			l[i], r[i] = 0, 0
		}

		first, last := max(at, 0), min(at+int64(len(l)), frames)
		if first >= last {
			return nil
		}

		n := int(last - first)
		if cap(buf) < n*frameBytes {
			buf = make([]byte, n*frameBytes)
		}

		b := buf[:n*frameBytes]
		if _, err := f.ReadAt(b, first*frameBytes); err != nil && !errors.Is(err, io.EOF) {
			return err
		}

		base := int(first - at)
		for i := range n {
			l[base+i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*8:]))
			r[base+i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*8+4:]))
		}

		return nil
	}
}

// FileSource is a set of WAV files by content hash, as RenderMix reads them.
type FileSource map[string]*WAVFile

// Frames is the length of a file.
func (s FileSource) Frames(h string) (int64, bool) {
	f, ok := s[h]
	if !ok {
		return 0, false
	}

	return f.Frames(), true
}

// ReadAt reads from a file of the set.
func (s FileSource) ReadAt(h string, at int64, l, r []float32) error {
	f, ok := s[h]
	if !ok {
		return fmt.Errorf("audio: the file %s is not open", h)
	}

	return f.ReadAt(at, l, r)
}

// Close closes every file of the set.
func (s FileSource) Close() {
	for _, f := range s {
		_ = f.Close()
	}
}

// Reader is the frames of one file as a FrameReader.
func (w *WAVFile) Reader() FrameReader { return w.ReadAt }

// signed16 is a 16-bit sample as the signed value its bits hold.
func signed16(u uint16) int16 { return int16(u) } //nolint:gosec // the bits of a 16-bit sample are its value
