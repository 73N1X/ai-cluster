package ipc

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

const SessionKeySize = 32
const handshakeTimeout = 5 * time.Second
const callTimeout = 30 * time.Second

var ErrAuthentication = errors.New("IPC authentication failed")

func decodeStrict(raw []byte, dst any) error {
	if !json.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fmt.Errorf("invalid IPC JSON")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("trailing IPC JSON")
	}
	return nil
}
func parseFrame(raw []byte) (*Message, error) {
	var m Message
	if len(raw) == 0 || len(raw) > MaxMessageSize {
		return nil, fmt.Errorf("invalid IPC payload size")
	}
	if err := decodeStrict(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}
func sendMessage(c Conn, m *Message) error {
	frame, err := Frame(m)
	if err != nil {
		return err
	}
	return c.Write(frame)
}
func receiveMessage(c Conn) (*Message, error) {
	raw, err := c.Read()
	if err != nil {
		return nil, err
	}
	return parseFrame(raw)
}
func nonce() (string, error) {
	var b [32]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}
func validHex(s string, n int) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == n && hex.EncodeToString(b) == s
}
func proof(key []byte, role, client, server string) string {
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "InferionIPC/v1/%s/%s/%s", role, client, server)
	return hex.EncodeToString(m.Sum(nil))
}
func verifyProof(got, want string) bool {
	return validHex(got, 32) && hmac.Equal([]byte(got), []byte(want))
}
func requestShape(m *Message) bool {
	return m.Type == "request" && m.Version == ProtocolVersion && validHex(m.ID, 16) && m.Method != "" && len(m.Result) == 0 && m.Error == nil
}
func responseShape(m *Message, id string) bool {
	return m.Type == "response" && m.Version == ProtocolVersion && m.ID == id && m.Method == "" && len(m.Params) == 0 && ((m.Error != nil) != (len(m.Result) > 0))
}
func deadline(ctx context.Context, limit time.Duration) time.Time {
	d := time.Now().Add(limit)
	if v, ok := ctx.Deadline(); ok && v.Before(d) {
		return v
	}
	return d
}
func serverHandshake(c Conn, key []byte) error {
	if err := c.SetDeadline(time.Now().Add(handshakeTimeout)); err != nil {
		return err
	}
	req, err := receiveMessage(c)
	if err != nil {
		return err
	}
	var hello struct {
		Nonce string `json:"nonce"`
	}
	if !requestShape(req) || req.Method != "ipc.handshake" || decodeStrict(req.Params, &hello) != nil || !validHex(hello.Nonce, 32) {
		return ErrAuthentication
	}
	sn, err := nonce()
	if err != nil {
		return err
	}
	challenge, err := NewResponse(req.ID, map[string]string{"nonce": sn, "proof": proof(key, "server", hello.Nonce, sn)})
	if err != nil {
		return err
	}
	if err = sendMessage(c, challenge); err != nil {
		return err
	}
	auth, err := receiveMessage(c)
	if err != nil {
		return err
	}
	var answer struct {
		Proof string `json:"proof"`
	}
	if !requestShape(auth) || auth.Method != "ipc.authenticate" || decodeStrict(auth.Params, &answer) != nil || !verifyProof(answer.Proof, proof(key, "client", hello.Nonce, sn)) {
		return ErrAuthentication
	}
	ack, err := NewResponse(auth.ID, map[string]bool{"authenticated": true})
	if err != nil {
		return err
	}
	return sendMessage(c, ack)
}
func clientHandshake(ctx context.Context, c Conn, key []byte) error {
	if err := c.SetDeadline(deadline(ctx, handshakeTimeout)); err != nil {
		return err
	}
	cn, err := nonce()
	if err != nil {
		return err
	}
	hello, err := NewRequest("ipc.handshake", map[string]string{"nonce": cn})
	if err != nil {
		return err
	}
	if err = sendMessage(c, hello); err != nil {
		return err
	}
	msg, err := receiveMessage(c)
	if err != nil {
		return err
	}
	var challenge struct {
		Nonce string `json:"nonce"`
		Proof string `json:"proof"`
	}
	if !responseShape(msg, hello.ID) || msg.Error != nil || decodeStrict(msg.Result, &challenge) != nil || !validHex(challenge.Nonce, 32) || !verifyProof(challenge.Proof, proof(key, "server", cn, challenge.Nonce)) {
		return ErrAuthentication
	}
	auth, err := NewRequest("ipc.authenticate", map[string]string{"proof": proof(key, "client", cn, challenge.Nonce)})
	if err != nil {
		return err
	}
	if err = sendMessage(c, auth); err != nil {
		return err
	}
	ack, err := receiveMessage(c)
	if err != nil {
		return err
	}
	var result struct {
		Authenticated bool `json:"authenticated"`
	}
	if !responseShape(ack, auth.ID) || ack.Error != nil || decodeStrict(ack.Result, &result) != nil || !result.Authenticated {
		return ErrAuthentication
	}
	return nil
}
