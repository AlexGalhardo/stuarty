package nativebridge

import (
	"encoding/binary"
	"errors"
	"io"
	"unicode/utf8"
)

const (
	maxFrame  = 4 << 20
	maxFields = 64
)

var errFrame = errors.New("invalid native bridge frame")

func readFrame(r io.Reader) ([]string, error) {
	var prefix [4]byte
	if _, err := io.ReadFull(r, prefix[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(prefix[:])
	if size < 4 || size > maxFrame {
		return nil, errFrame
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	defer clear(payload)

	fields := make([]string, 0, 8)
	for len(payload) > 0 {
		if len(payload) < 4 || len(fields) == maxFields {
			return nil, errFrame
		}
		size := binary.BigEndian.Uint32(payload[:4])
		payload = payload[4:]
		if size > maxFrame || int(size) > len(payload) || !utf8.Valid(payload[:size]) {
			return nil, errFrame
		}
		fields = append(fields, string(payload[:size]))
		payload = payload[size:]
	}
	return fields, nil
}

func writeFrame(w io.Writer, fields []string) error {
	if len(fields) == 0 || len(fields) > maxFields {
		return errFrame
	}
	total := 0
	var lengths [maxFields]uint32
	for i, field := range fields {
		length := len(field)
		if length > maxFrame || length > maxFrame-total-4 || !utf8.ValidString(field) {
			return errFrame
		}
		lengths[i] = uint32(length)
		total += length + 4
	}

	data := make([]byte, 0, total+4)
	data = binary.BigEndian.AppendUint32(data, uint32(total))
	for i, field := range fields {
		data = binary.BigEndian.AppendUint32(data, lengths[i])
		data = append(data, field...)
	}
	defer clear(data)
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}
