package installer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ivan/rmm/internal/agent/executor"
)

// DownloadWithResume downloads an installer artifact from a presigned SeaweedFS S3 URL with automatic
// HTTP Range (206 Partial Content) resume on transient network drops and verifies the exact SHA-256 digest.
func DownloadWithResume(
	ctx context.Context,
	url string,
	destPath string,
	expectedSHA256 string,
	onChunk executor.OutputCallback,
) error {
	const maxAttempts = 4
	client := &http.Client{Timeout: 0} // lifetime bounded by ctx

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		var offset int64
		if st, err := os.Stat(destPath); err == nil {
			offset = st.Size()
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		if offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		}

		resp, err := client.Do(req)
		if err != nil {
			if attempt == maxAttempts || ctx.Err() != nil {
				return fmt.Errorf("download failed after %d attempts: %w", attempt, err)
			}
			emit(onChunk, "stdout", fmt.Sprintf("[download] transient error (%v), retrying with HTTP Range resume...\n", err))
			time.Sleep(time.Duration(attempt*2) * time.Second)
			continue
		}

		var flag int
		switch resp.StatusCode {
		case http.StatusOK:
			// Server returned full body from byte 0.
			flag = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
			offset = 0
		case http.StatusPartialContent:
			flag = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		case http.StatusRequestedRangeNotSatisfiable:
			// Already completely downloaded.
			_ = resp.Body.Close()
			return verifySHA256(destPath, expectedSHA256)
		default:
			_ = resp.Body.Close()
			return fmt.Errorf("download returned unexpected HTTP %d", resp.StatusCode)
		}

		f, err := os.OpenFile(destPath, flag, 0o600)
		if err != nil {
			_ = resp.Body.Close()
			return err
		}

		_, copyErr := io.Copy(f, resp.Body)
		_ = f.Close()
		_ = resp.Body.Close()

		if copyErr != nil {
			if attempt == maxAttempts || ctx.Err() != nil {
				return fmt.Errorf("stream interrupted: %w", copyErr)
			}
			emit(onChunk, "stdout", fmt.Sprintf("[download] stream interrupted (%v), resuming via HTTP Range...\n", copyErr))
			time.Sleep(time.Duration(attempt*2) * time.Second)
			continue
		}

		return verifySHA256(destPath, expectedSHA256)
	}
	return errors.New("download retries exhausted")
}

func verifySHA256(filePath, expectedHex string) error {
	expectedHex = strings.ToLower(strings.TrimSpace(expectedHex))
	if expectedHex == "" {
		return nil
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != expectedHex {
		return fmt.Errorf("SHA-256 mismatch: expected %s, got %s", expectedHex, got)
	}
	return nil
}

// UploadFailureLog uploads a verbose installer log file to SeaweedFS via presigned PUT URL.
func UploadFailureLog(ctx context.Context, putURL, logPath string) bool {
	if putURL == "" || logPath == "" {
		return false
	}
	st, err := os.Stat(logPath)
	if err != nil || st.Size() == 0 {
		return false
	}
	f, err := os.Open(logPath)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	upCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(upCtx, http.MethodPut, putURL, f)
	if err != nil {
		return false
	}
	req.ContentLength = st.Size()
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

func emit(cb executor.OutputCallback, stream, msg string) {
	if cb != nil {
		cb(stream, msg)
	}
}
