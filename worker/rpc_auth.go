package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"time"
)

const rpcSessionTokenBytes = 32

const rpcAuthenticationTimeout = 5 * time.Second

func generateRPCSessionToken() (string, error) {

	token := make([]byte, rpcSessionTokenBytes)

	if _, err := rand.Read(token); err != nil {
		return "", err
	}

	return hex.EncodeToString(token), nil
}

func decodeRPCSessionToken(
	token string,
) ([]byte, error) {

	decoded, err := hex.DecodeString(token)

	if err != nil ||
		len(decoded) != rpcSessionTokenBytes {

		return nil, fmt.Errorf(
			"invalid RPC session credential",
		)
	}

	return decoded, nil
}

func authenticateRPCServer(
	conn net.Conn,
	expected string,
) error {

	token, err := decodeRPCSessionToken(expected)

	if err != nil {
		return err
	}

	if err := conn.SetDeadline(
		time.Now().Add(rpcAuthenticationTimeout),
	); err != nil {
		return err
	}

	defer conn.SetDeadline(time.Time{})

	received := make([]byte, rpcSessionTokenBytes)

	if _, err := io.ReadFull(
		conn, received,
	); err != nil {
		return err
	}

	if subtle.ConstantTimeCompare(
		token, received,
	) != 1 {

		return fmt.Errorf(
			"RPC authentication rejected",
		)
	}

	written, err := conn.Write([]byte{1})

	if err != nil {
		return err
	}

	if written != 1 {
		return io.ErrShortWrite
	}

	return nil
}

func authenticateRPCClient(
	conn net.Conn,
	credential string,
) error {

	token, err := decodeRPCSessionToken(credential)

	if err != nil {
		return err
	}

	if err := conn.SetDeadline(
		time.Now().Add(rpcAuthenticationTimeout),
	); err != nil {
		return err
	}

	defer conn.SetDeadline(time.Time{})

	written, err := conn.Write(token)

	if err != nil {
		return err
	}

	if written != len(token) {
		return io.ErrShortWrite
	}

	var response [1]byte

	if _, err := io.ReadFull(
		conn, response[:],
	); err != nil {
		return err
	}

	if response[0] != 1 {
		return fmt.Errorf(
			"RPC authentication not confirmed",
		)
	}

	return nil
}
