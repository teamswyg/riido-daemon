//go:build riido_windows_renewal

package securecredential

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"time"
)

const (
	renewalService  = "RiidoCLIRenewal"
	renewalEndpoint = `\\.\pipe\RiidoCLIRenewal-v1`
	renewalTimeout  = 5 * time.Second
)

func writeRenewalFrame(w io.Writer, body []byte) error {
	if len(body) == 0 || len(body) > maxMessageBytes {
		return ErrUnavailable
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(body)))
	if n, e := w.Write(header[:]); e != nil || n != len(header) {
		return ErrUnavailable
	}
	if n, e := w.Write(body); e != nil || n != len(body) {
		return ErrUnavailable
	}
	return nil
}

func readRenewalFrame(r io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, ErrUnavailable
	}
	n := binary.BigEndian.Uint32(header[:])
	if n == 0 || n > maxMessageBytes {
		return nil, ErrUnavailable
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		clear(body)
		return nil, ErrUnavailable
	}
	return body, nil
}

func windowsRenewalRequest(req request, value []byte) (any, error) {
	if !validRenewalRequest(req, value) {
		return nil, ErrUnavailable
	}
	req.Interactive = false
	ctx, cancel := context.WithTimeout(context.Background(), renewalTimeout)
	defer cancel()
	// Exclude FILE_CREATE_PIPE_INSTANCE and prevent server impersonation.
	c, err := dialRenewal(ctx, renewalEndpoint)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer func() { _ = c.Close() }()
	if !serviceOwnsPipe(c) {
		return nil, ErrUnavailable
	}
	return exchangeRenewal(c, req)
}

func exchangeRenewal(c *renewalConn, req request) (any, error) {
	if c.SetDeadline(time.Now().Add(renewalTimeout)) != nil {
		return nil, ErrUnavailable
	}
	body, err := json.Marshal(req)
	defer clear(body)
	if err != nil || writeRenewalFrame(c, body) != nil {
		return nil, ErrUnavailable
	}
	raw, err := readRenewalFrame(c)
	defer clear(raw)
	if err != nil {
		return nil, ErrUnavailable
	}
	// The server closes only after receipt so a disconnect cannot discard a reply.
	if n, e := c.Write([]byte{1}); e != nil || n != 1 {
		return nil, ErrUnavailable
	}
	var reply response
	if json.Unmarshal(raw, &reply) != nil || reply.Version != 1 {
		return nil, ErrUnavailable
	}
	if !reply.OK && reply.Error != nil && reply.Error.Code == "NOT_FOUND" && req.Operation == "session-load" {
		return nil, ErrNotFound
	}
	if !reply.OK || reply.Error != nil || !validResponse(req.Operation, reply) {
		return nil, ErrUnavailable
	}
	return reply.Data, nil
}

func handleRenewal(c *renewalConn, sid string) {
	if c.SetDeadline(time.Now().Add(renewalTimeout)) != nil {
		return
	}
	input, err := readRenewalFrame(c)
	if err != nil {
		return
	}
	defer clear(input)
	data, opErr := renewalRecord(sid, input)
	var out bytes.Buffer
	if writeWindowsResponse(&out, data, opErr) != nil {
		return
	}
	defer clear(out.Bytes())
	if writeRenewalFrame(c, out.Bytes()) == nil {
		var ack [1]byte
		_, _ = io.ReadFull(c, ack[:])
	}
}
