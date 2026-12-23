// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

type registrySnapshot struct {
	Key       string `json:"key"`
	ValueName string `json:"valueName"`
	Exists    bool   `json:"exists"`
	ValueType uint32 `json:"valueType"`
	Data      []byte `json:"data"`
}

// registryCopy is the file of a snapshot. It also holds the value as registry-set saves it,
// because a journal points to this file when a recovery leaves the value. PriorType is empty for
// a value that registry-set cannot write exactly.
type registryCopy struct {
	registrySnapshot
	Existed   bool   `json:"existed"`
	PriorType string `json:"priorType,omitempty"`
	PriorData string `json:"priorData,omitempty"`
}

func newRegistryCopy(snapshot registrySnapshot) registryCopy {
	file := registryCopy{registrySnapshot: snapshot, Existed: snapshot.Exists}
	value := RegistryValue{Key: snapshot.Key, ValueName: snapshot.ValueName}
	switch snapshot.ValueType {
	case RegistryTypeDWORD:
		if len(snapshot.Data) != 4 {
			return file
		}
		value.ValueType, value.Data = "REG_DWORD", strconv.FormatUint(uint64(binary.LittleEndian.Uint32(snapshot.Data)), 10)
	case RegistryTypeSZ, RegistryTypeExpandSZ:
		characters := make([]uint16, len(snapshot.Data)/2)
		for index := range characters {
			characters[index] = binary.LittleEndian.Uint16(snapshot.Data[index*2:])
		}
		value.ValueType, value.Data = "REG_SZ", strings.TrimSuffix(string(utf16.Decode(characters)), "\x00")
		if snapshot.ValueType == RegistryTypeExpandSZ {
			value.ValueType = "REG_EXPAND_SZ"
		}
		if strings.ContainsRune(value.Data, 0) {
			return file // Windows would write the part before the zero
		}
	default:
		return file
	}
	if written, err := desiredRegistrySnapshot(&value); err == nil && registrySnapshotsEqual(written, snapshot) {
		file.PriorType, file.PriorData = value.ValueType, value.Data
	}
	return file
}

func readRegistrySnapshot(
	ctx context.Context,
	reader RegistryReader,
	value *RegistryValue,
) (registrySnapshot, error) {
	if reader == nil {
		return registrySnapshot{}, fmt.Errorf("registry action requires a read-only registry reader")
	}
	if value == nil {
		return registrySnapshot{}, fmt.Errorf("registry action has no desired value")
	}
	if err := checkSnapshotContext(ctx); err != nil {
		return registrySnapshot{}, err
	}
	result, err := reader.ReadValue(ctx, value.Key, value.ValueName)
	if err != nil {
		return registrySnapshot{}, err
	}
	if !result.Exists && (result.ValueType != 0 || len(result.Data) != 0) {
		return registrySnapshot{}, fmt.Errorf("absent registry value returned type or data")
	}
	return registrySnapshot{
		Key: value.Key, ValueName: value.ValueName, Exists: result.Exists,
		ValueType: result.ValueType, Data: append([]byte(nil), result.Data...),
	}, nil
}

// registryCopyServesRevert says whether a journal can point to the copy at path. It cannot when
// registry-set does not write the type of the earlier value, or when an older engine made the
// copy: a revert would take that value for one that did not exist, and delete it.
func registryCopyServesRevert(path string) bool {
	data, _, err := safepath.ReadRegularFile(path)
	if err != nil {
		return false
	}
	var file registryCopy
	return json.Unmarshal(data, &file) == nil && file.Existed == file.Exists && (!file.Exists || file.PriorType != "")
}

func persistRegistrySnapshot(path string, snapshot registrySnapshot) error {
	data, err := json.Marshal(newRegistryCopy(snapshot))
	if err != nil {
		return err
	}
	if err := safepath.AtomicWriteFile(path, append(data, '\n'), 0o600); err != nil {
		return err
	}
	verified, err := loadRegistrySnapshot(path)
	if err != nil {
		return err
	}
	if !registrySnapshotsEqual(snapshot, verified) {
		return fmt.Errorf("registry snapshot verification mismatch")
	}
	return nil
}

func loadRegistrySnapshot(path string) (registrySnapshot, error) {
	written, mode, err := safepath.ReadRegularFile(path)
	if err != nil {
		return registrySnapshot{}, err
	}
	if runtime.GOOS != "windows" && mode.Perm() != 0o600 {
		return registrySnapshot{}, fmt.Errorf("registry snapshot mode is %#o, want 0600", mode.Perm())
	}
	var snapshot registrySnapshot
	if err := json.Unmarshal(written, &snapshot); err != nil {
		return registrySnapshot{}, err
	}
	return snapshot, nil
}

func registrySnapshotsEqual(left, right registrySnapshot) bool {
	return left.Key == right.Key && left.ValueName == right.ValueName && left.Exists == right.Exists &&
		left.ValueType == right.ValueType && bytes.Equal(left.Data, right.Data)
}

func digestRegistrySnapshot(snapshot registrySnapshot) string {
	hasher := sha256.New()
	writeDigestString(hasher, "endstate-registry-state-v1")
	writeDigestString(hasher, strings.ToLower(snapshot.Key))
	writeDigestString(hasher, strings.ToLower(snapshot.ValueName))
	if !snapshot.Exists {
		writeDigestString(hasher, "absent")
		return hex.EncodeToString(hasher.Sum(nil))
	}
	writeDigestString(hasher, "value")
	writeDigestUint64(hasher, uint64(snapshot.ValueType))
	writeDigestUint64(hasher, uint64(len(snapshot.Data)))
	_, _ = hasher.Write(snapshot.Data)
	return hex.EncodeToString(hasher.Sum(nil))
}

// hasRegistryDigest reports whether snapshot is the value that digest records. A text or a list has the same
// content with and without a zero at its end, and Windows adds one when it can.
func hasRegistryDigest(snapshot registrySnapshot, digest string) bool {
	if digestRegistrySnapshot(snapshot) == digest {
		return true
	}
	end := len(snapshot.Data) - 2
	if !snapshot.Exists || end < 2 || snapshot.Data[end] != 0 || snapshot.Data[end+1] != 0 {
		return false
	}
	switch snapshot.ValueType {
	case 1, 2, 7: // REG_SZ, REG_EXPAND_SZ, REG_MULTI_SZ
		snapshot.Data = snapshot.Data[:end]
		return digestRegistrySnapshot(snapshot) == digest
	}
	return false
}

func desiredRegistrySnapshot(value *RegistryValue) (registrySnapshot, error) {
	if value == nil {
		return registrySnapshot{}, fmt.Errorf("registry action has no desired value")
	}
	valueType := strings.ToUpper(strings.TrimSpace(value.ValueType))
	var raw []byte
	var numericType uint32
	switch valueType {
	case "REG_DWORD":
		parsed, err := parseDWORD(value.Data)
		if err != nil {
			return registrySnapshot{}, err
		}
		raw = make([]byte, 4)
		binary.LittleEndian.PutUint32(raw, uint32(parsed))
		numericType = RegistryTypeDWORD
	case "REG_SZ", "REG_EXPAND_SZ":
		encoded := utf16.Encode([]rune(value.Data + "\x00"))
		raw = make([]byte, len(encoded)*2)
		for index, character := range encoded {
			binary.LittleEndian.PutUint16(raw[index*2:], character)
		}
		if valueType == "REG_SZ" {
			numericType = RegistryTypeSZ
		} else {
			numericType = RegistryTypeExpandSZ
		}
	default:
		return registrySnapshot{}, fmt.Errorf("unsupported desired registry type %q", value.ValueType)
	}
	return registrySnapshot{
		Key: value.Key, ValueName: value.ValueName, Exists: true, ValueType: numericType, Data: raw,
	}, nil
}

func registryStateRecord(snapshot registrySnapshot, backupPath string) StateRecord {
	kind := StateRegistryValue
	if !snapshot.Exists {
		kind = StateAbsent
	}
	return StateRecord{Kind: kind, Digest: digestRegistrySnapshot(snapshot), BackupPath: backupPath}
}
