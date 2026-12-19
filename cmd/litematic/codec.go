package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
)

const (
	magic       = "OSTLTM01"
	headerSize  = 48
	maxFileSize = 128 * 1024 * 1024
	maxNBTSize  = 256 * 1024 * 1024
)

func isStored(data []byte) bool { return bytes.HasPrefix(data, []byte(magic)) }
func isGzip(data []byte) bool   { return bytes.HasPrefix(data, []byte{0x1f, 0x8b, 8}) }
func isZip(data []byte) bool {
	return bytes.HasPrefix(data, []byte("PK\x03\x04")) || bytes.HasPrefix(data, []byte("PK\x05\x06")) || bytes.HasPrefix(data, []byte("PK\x07\x08"))
}

func checkSize(data []byte) error {
	if len(data) > maxFileSize {
		return fmt.Errorf("投影文件超过 128 MiB 处理上限")
	}
	return nil
}

func (a app) restorePCF(directory string, pcf []byte) ([]byte, error) {
	if err := os.WriteFile(filepath.Join(directory, "input.pcf"), pcf, 0600); err != nil {
		return nil, err
	}
	if err := a.precomp(directory, "-r", "-orestored.litematic", "input.pcf"); err != nil {
		return nil, err
	}
	return readFile(filepath.Join(directory, "restored.litematic"))
}

func (a app) decode(data []byte) ([]byte, error) {
	if err := checkSize(data); err != nil {
		return nil, err
	}
	if !isStored(data) {
		if !isGzip(data) && !isZip(data) {
			return nil, fmt.Errorf("不支持的投影格式；需要 gzip、ZIP 或 OSTLTM01")
		}
		return data, nil
	}
	if len(data) <= headerSize {
		return nil, fmt.Errorf("投影存储头或 PCF 载荷被截断")
	}
	length := binary.BigEndian.Uint64(data[8:16])
	if length == 0 || length > maxFileSize {
		return nil, fmt.Errorf("投影原始长度无效")
	}
	directory, err := a.temporary()
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(directory)
	restored, err := a.restorePCF(directory, data[headerSize:])
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(restored)
	if uint64(len(restored)) != length || !bytes.Equal(hash[:], data[16:48]) {
		return nil, fmt.Errorf("投影还原长度或 SHA-256 不匹配")
	}
	if !isGzip(restored) {
		return nil, fmt.Errorf("存储载荷没有还原为 gzip 投影")
	}
	return restored, nil
}

func (a app) encode(data []byte) ([]byte, error) {
	if err := checkSize(data); err != nil {
		return nil, err
	}
	if isStored(data) {
		_, err := a.decode(data)
		return data, err
	}
	// An existing .litematic is a world ZIP. Preserve it byte for byte.
	if isZip(data) {
		return data, nil
	}
	if !isGzip(data) {
		return nil, fmt.Errorf("仅支持预处理 gzip 投影；ZIP 存档原样保留")
	}
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	nbt, err := readLimited(reader, maxNBTSize)
	_ = reader.Close()
	if err != nil {
		return nil, err
	}
	if len(nbt) == 0 || nbt[0] != 10 {
		return nil, fmt.Errorf("gzip 内容不是 NBT 根复合标签")
	}
	directory, err := a.temporary()
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(directory)
	// The filename is embedded in PCF and is part of the frozen storage protocol.
	if err := os.WriteFile(filepath.Join(directory, "input.litematic"), data, 0600); err != nil {
		return nil, err
	}
	if err := a.precomp(directory, "-cn", "-t+g", "-d0", "-pfverify+", "-oconverted.pcf", "input.litematic"); err != nil {
		return nil, err
	}
	pcf, err := readFile(filepath.Join(directory, "converted.pcf"))
	if err != nil {
		return nil, err
	}
	restored, err := a.restorePCF(directory, pcf)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(restored, data) {
		return nil, fmt.Errorf("预处理逐字节还原验证失败")
	}
	stored := make([]byte, headerSize, headerSize+len(pcf))
	copy(stored, magic)
	binary.BigEndian.PutUint64(stored[8:16], uint64(len(data)))
	hash := sha256.Sum256(data)
	copy(stored[16:48], hash[:])
	stored = append(stored, pcf...)
	return stored, checkSize(stored)
}
