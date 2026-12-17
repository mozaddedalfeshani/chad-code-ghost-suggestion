package main

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestReadsFramedMessagesOneByOne(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("Content-Length: 2\r\n\r\n{}content-length: 8\r\n\r\n[1,\"é\"]"))
	first, _ := readMessage(reader)
	assertEqual(t, string(first), "{}")
	second, _ := readMessage(reader)
	assertEqual(t, string(second), "[1,\"é\"]")
	if _, err := readMessage(reader); err != io.EOF {
		t.Errorf("want io.EOF at the end, got %v", err)
	}
}

func TestSkipsAHeaderBlockWithoutALength(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("X-Other: 1\r\n\r\nContent-Length: 2\r\n\r\n{}"))
	body, _ := readMessage(reader)
	assertEqual(t, string(body), "{}")
}

func TestWritesTheLengthInBytes(t *testing.T) {
	var out bytes.Buffer
	writeMessage(&out, "é")
	assertEqual(t, out.String(), "Content-Length: 4\r\n\r\n\"é\"")
}
