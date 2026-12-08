package e2b

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
)

// connectFlagEnd marks the terminal Connect frame. The HTTP status can still
// be 200 when this frame carries an RPC error.
const connectFlagEnd = 0x02

func writeConnectFrames(w io.Writer, messages ...any) error {
	for _, message := range messages {
		payload, err := json.Marshal(message)
		if err != nil {
			return err
		}
		var header [5]byte
		binary.BigEndian.PutUint32(header[1:], uint32(len(payload)))
		if _, err := w.Write(header[:]); err != nil {
			return err
		}
		if _, err := w.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

type connectFrame struct {
	flags   byte
	payload []byte
}

func readConnectFrame(r io.Reader) (connectFrame, error) {
	var header [5]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return connectFrame{}, err
	}
	length := binary.BigEndian.Uint32(header[1:])
	if length > 8<<20 {
		return connectFrame{}, fmt.Errorf("e2b connect frame is %d bytes", length)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return connectFrame{}, err
	}
	return connectFrame{flags: header[0], payload: payload}, nil
}

type connectEnd struct {
	Error json.RawMessage `json:"error"`
}

func (f connectFrame) endError() error {
	if f.flags&connectFlagEnd == 0 || len(f.payload) == 0 {
		return nil
	}
	var end connectEnd
	if err := json.Unmarshal(f.payload, &end); err != nil {
		return nil
	}
	if len(end.Error) == 0 || string(end.Error) == "null" {
		return nil
	}
	return fmt.Errorf("e2b connect: %s", string(end.Error))
}
