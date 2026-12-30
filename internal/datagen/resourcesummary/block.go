package resourcesummary

import (
	"bufio"
	"errors"
	"os"
)

func readResultBlock(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, wrapError("open run log "+path, err)
	}
	block, scanErr := scanResultBlock(file, path)
	err = closeFile(file, scanErr)
	if err != nil {
		return nil, err
	}
	return block, nil
}

func scanResultBlock(file *os.File, path string) ([]byte, error) {
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, initialLineBytes), maxLineBytes)
	var block []byte
	inBlock := false
	for scanner.Scan() {
		line := scanner.Text()
		if !inBlock && line == resultBlockStart {
			inBlock = true
		}
		if !inBlock {
			continue
		}
		block = append(block, line...)
		block = append(block, '\n')
		if line == resultBlockEnd {
			return block, nil
		}
	}
	scanErr := scanner.Err()
	if scanErr != nil {
		return nil, wrapError("scan run log "+path, scanErr)
	}
	return nil, errors.New("run log " + path + " has no complete indented result")
}
