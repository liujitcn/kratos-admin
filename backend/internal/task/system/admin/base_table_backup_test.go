package admin

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"

	"github.com/liujitcn/kratos-kit/oss"
)

type verificationStorage struct {
	oss.OSS
	content                 []byte
	readErr                 error
	uploaded, read, deleted string
}

// Upload 记录上传路径，模拟服务端已确认写入。
func (s *verificationStorage) Upload(name, directory, _ string) (string, error) {
	s.uploaded = directory + "/" + name
	return s.uploaded, nil
}

// GetFileByte 模拟对象存储回读。
func (s *verificationStorage) GetFileByte(key string) ([]byte, error) {
	s.read = key
	return s.content, s.readErr
}

// DeleteFile 记录校验未通过时清理的对象。
func (s *verificationStorage) DeleteFile(key string) error {
	s.deleted = key
	return nil
}

// TestUploadVerifiedObject 验证上传成功仍须回读原路径，并拒绝截断、等长损坏与回读失败。
func TestUploadVerifiedObject(t *testing.T) {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("data")))
	for _, tc := range []struct {
		name, content string
		readErr       error
		valid         bool
	}{
		{"原始内容", "data", nil, true}, {"截断", "dat", nil, false}, {"内容损坏", "DATA", nil, false}, {"无法回读", "", errors.New("读取失败"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storage := &verificationStorage{content: []byte(tc.content), readErr: tc.readErr}
			err := uploadVerifiedObject(storage, "file.sql", "archive", "", 4, digest)
			if (err == nil) != tc.valid || storage.uploaded != "archive/file.sql" || storage.read != storage.uploaded {
				t.Fatalf("回读路径或校验结果错误: %+v, %v", storage, err)
			}
			if tc.valid && storage.deleted != "" || !tc.valid && storage.deleted != storage.uploaded {
				t.Fatalf("清理了错误的对象: %q", storage.deleted)
			}
		})
	}
}
