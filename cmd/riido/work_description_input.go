package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// The work change API accepts at most 128 KiB of Markdown.
const maxWorkDescriptionBytes = 128 << 10

func readWorkDescription(path string, stdin io.Reader) (string, error) {
	if strings.HasPrefix(path, "--") {
		return "", errors.New("--로 시작하는 본문 파일 이름 앞에 ./를 붙이세요")
	}
	reader := stdin
	if path != "-" {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return "", errors.New("본문을 읽을 수 있는 일반 파일 경로를 지정하세요. 표준 입력은 -로 지정하세요")
		}
		if info.Size() > maxWorkDescriptionBytes {
			return "", errors.New("작업 본문은 128 KiB 이하여야 합니다")
		}
		file, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("본문 파일을 열 수 없습니다: %w", err)
		}
		defer file.Close()
		reader = file
	}
	if reader == nil {
		return "", errors.New("본문을 읽을 표준 입력이 없습니다")
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxWorkDescriptionBytes+1))
	if err != nil {
		return "", fmt.Errorf("작업 본문을 읽을 수 없습니다: %w", err)
	}
	if len(data) > maxWorkDescriptionBytes {
		return "", errors.New("작업 본문은 128 KiB 이하여야 합니다")
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", errors.New("작업 본문은 널 문자 없는 UTF-8 텍스트여야 합니다")
	}
	return string(data), nil
}
