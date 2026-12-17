package main

// LSP-style framing: `Content-Length: N\r\n\r\n` then N bytes of JSON.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// maxMessageBytes guards against a broken length header asking for gigabytes.
const maxMessageBytes = 256 << 20

// readMessage returns the next body, or io.EOF when Chad closed stdin. Headers without a length are skipped.
func readMessage(reader *bufio.Reader) ([]byte, error) {
	for {
		length := -1
		for {
			header, err := reader.ReadString('\n')
			if err != nil {
				if err == io.EOF && header != "" {
					return nil, io.ErrUnexpectedEOF
				}
				return nil, err
			}
			header = strings.TrimSpace(header)
			if header == "" {
				break
			}
			name, value, found := strings.Cut(header, ":")
			if found && strings.EqualFold(strings.TrimSpace(name), "content-length") {
				if parsed, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && parsed >= 0 && parsed <= maxMessageBytes {
					length = parsed
				}
			}
		}
		if length < 0 {
			continue
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			return nil, err
		}
		return body, nil
	}
}

func writeMessage(writer io.Writer, message any) error {
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(writer, "Content-Length: %d\r\n\r\n%s", len(body), body)
	return err
}
