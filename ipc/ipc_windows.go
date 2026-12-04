//go:build windows

package ipc

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const pipeNamePrefix = `\\.\pipe\InferionIPC-`

func currentUserSID() (string, error) {
	token, err := windows.OpenCurrentProcessToken()

	if err != nil {
		return "", err
	}

	defer token.Close()

	user, err := token.GetTokenUser()

	if err != nil {
		return "", err
	}

	if user.User.Sid == nil {
		return "", fmt.Errorf("missing current user SID")
	}

	return user.User.Sid.String(), nil
}

func PipeName(master, channel string) (string, error) {
	if strings.TrimSpace(master) == "" {
		return "", fmt.Errorf("missing master identity")
	}

	if channel != "dev" && channel != "stable" {
		return "", fmt.Errorf("invalid release channel")
	}

	sid, err := currentUserSID()

	if err != nil {
		return "", err
	}

	identity, err := json.Marshal([]string{
		sid,
		master,
		channel,
	})

	if err != nil {
		return "", err
	}

	hash := sha256.Sum256(identity)

	return pipeNamePrefix +
		fmt.Sprintf("%x", hash[:16]), nil
}

func NewPipeTransport(
	master string,
	channel string,
) (Transport, error) {

	name, err := PipeName(master, channel)

	if err != nil {
		return nil, err
	}

	sid, err := currentUserSID()

	if err != nil {
		return nil, err
	}

	// Protected DACL restricted to the current user.
	// go-winio creates a local-only named pipe.
	descriptor := fmt.Sprintf(
		"D:P(A;;GA;;;%s)",
		sid,
	)

	listener, err := winio.ListenPipe(
		name,
		&winio.PipeConfig{
			SecurityDescriptor: descriptor,
			MessageMode:        false,
			InputBufferSize:    MaxMessageSize + FrameHeaderSize,
			OutputBufferSize:   MaxMessageSize + FrameHeaderSize,
		},
	)

	if err != nil {
		return nil, fmt.Errorf(
			"create local IPC endpoint: %w",
			err,
		)
	}

	return &streamTransport{
		listener: listener,
	}, nil
}

func DialPipeContext(
	ctx context.Context,
	name string,
) (Conn, error) {

	if !strings.HasPrefix(name, pipeNamePrefix) {
		return nil, fmt.Errorf(
			"invalid Inferion local IPC endpoint",
		)
	}

	suffix := strings.TrimPrefix(
		name,
		pipeNamePrefix,
	)

	if len(suffix) != 32 {
		return nil, fmt.Errorf("invalid pipe identity")
	}

	for _, ch := range suffix {
		if !strings.ContainsRune(
			"0123456789abcdef",
			ch,
		) {
			return nil, fmt.Errorf(
				"invalid pipe identity",
			)
		}
	}

	conn, err := winio.DialPipeContext(
		ctx,
		name,
	)

	if err != nil {
		return nil, err
	}

	return wrapStreamConn(conn), nil
}

func DialPipe(
	name string,
	timeout time.Duration,
) (Conn, error) {

	if timeout <= 0 {
		return nil, fmt.Errorf("invalid dial timeout")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		timeout,
	)

	defer cancel()

	return DialPipeContext(ctx, name)
}
