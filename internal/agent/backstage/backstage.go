package backstage

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ivan/rmm/internal/agent/winreg"
	"github.com/ivan/rmm/pkg/protocol"
)

const maxFileTransferBytes = 8 * 1024 * 1024 // 8 MiB raw (~10.7 MiB base64)

// HandleRequest executes a live backstage troubleshooting action without disturbing the logged-in user.
func HandleRequest(ctx context.Context, req protocol.BackstageRequest) protocol.BackstageResponse {
	resp := protocol.BackstageResponse{RequestID: req.RequestID}
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "process_list":
		procs, err := listProcesses(ctx)
		if err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.OK = true
		resp.Processes = procs
		return resp

	case "process_kill":
		if err := killProcess(req.PID); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.OK = true
		resp.Message = fmt.Sprintf("Process %d terminated", req.PID)
		return resp

	case "service_list":
		svcs, err := listServices(ctx)
		if err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.OK = true
		resp.Services = svcs
		return resp

	case "service_action":
		msg, err := controlService(ctx, req.ServiceName, req.ServiceOp)
		if err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.OK = true
		resp.Message = msg
		return resp

	case "fs_list":
		return handleFSList(req.RequestID, req.Path)

	case "fs_read":
		return handleFSRead(req.RequestID, req.Path, req.MaxBytes)

	case "fs_write":
		return handleFSWrite(req.RequestID, req.Path, req.DataBase64)

	case "fs_mkdir":
		return handleFSMkdir(req.RequestID, req.Path)

	case "fs_delete":
		return handleFSDelete(req.RequestID, req.Path)

	case "reg_list":
		return handleRegList(req)

	case "reg_op":
		return handleRegOp(req)

	default:
		resp.Error = fmt.Sprintf("unsupported backstage action %q", req.Action)
		return resp
	}
}

func handleFSList(reqID, rawPath string) protocol.BackstageResponse {
	resp := protocol.BackstageResponse{RequestID: reqID}
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		roots := listFilesystemRoots()
		resp.OK = true
		resp.Path = ""
		resp.ParentPath = ""
		resp.Entries = roots
		return resp
	}

	absPath := normalizePath(clean)
	entries, err := os.ReadDir(absPath)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}

	out := make([]protocol.FileEntry, 0, len(entries))
	for _, de := range entries {
		full := filepath.Join(absPath, de.Name())
		fe := protocol.FileEntry{
			Name:  de.Name(),
			Path:  full,
			IsDir: de.IsDir(),
		}
		if info, err := de.Info(); err == nil {
			fe.SizeBytes = info.Size()
			mt := info.ModTime().UTC()
			fe.ModTime = &mt
			fe.Mode = info.Mode().String()
		}
		out = append(out, fe)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})

	resp.OK = true
	resp.Path = absPath
	resp.ParentPath = computeParentPath(absPath)
	resp.Entries = out
	return resp
}

func handleFSRead(reqID, rawPath string, maxBytes int64) protocol.BackstageResponse {
	resp := protocol.BackstageResponse{RequestID: reqID}
	absPath := normalizePath(strings.TrimSpace(rawPath))
	if absPath == "" {
		resp.Error = "path is required"
		return resp
	}
	fi, err := os.Stat(absPath)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	if fi.IsDir() {
		resp.Error = "cannot read a directory"
		return resp
	}
	limit := maxBytes
	if limit <= 0 || limit > maxFileTransferBytes {
		limit = maxFileTransferBytes
	}

	f, err := os.Open(absPath)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	truncated := false
	if int64(len(data)) > limit {
		data = data[:limit]
		truncated = true
	}

	resp.OK = true
	resp.Path = absPath
	resp.SizeBytes = fi.Size()
	resp.Truncated = truncated
	resp.DataBase64 = base64.StdEncoding.EncodeToString(data)
	return resp
}

func handleFSWrite(reqID, rawPath, dataB64 string) protocol.BackstageResponse {
	resp := protocol.BackstageResponse{RequestID: reqID}
	absPath := normalizePath(strings.TrimSpace(rawPath))
	if absPath == "" {
		resp.Error = "path is required"
		return resp
	}
	decoded, err := base64.StdEncoding.DecodeString(dataB64)
	if err != nil {
		resp.Error = fmt.Sprintf("invalid base64 payload: %v", err)
		return resp
	}
	if int64(len(decoded)) > maxFileTransferBytes {
		resp.Error = fmt.Sprintf("file exceeds maximum transfer size of %d bytes", maxFileTransferBytes)
		return resp
	}
	dir := filepath.Dir(absPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		resp.Error = err.Error()
		return resp
	}
	tmp, err := os.CreateTemp(dir, ".rmm-upload-*")
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(decoded); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		resp.Error = err.Error()
		return resp
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		resp.Error = err.Error()
		return resp
	}
	if err := os.Rename(tmpName, absPath); err != nil {
		// On Windows, rename over an existing file may fail if target exists; remove & retry.
		_ = os.Remove(absPath)
		if err2 := os.Rename(tmpName, absPath); err2 != nil {
			_ = os.Remove(tmpName)
			resp.Error = err2.Error()
			return resp
		}
	}

	resp.OK = true
	resp.Path = absPath
	resp.SizeBytes = int64(len(decoded))
	resp.Message = fmt.Sprintf("Uploaded %d bytes to %s", len(decoded), absPath)
	return resp
}

func handleFSMkdir(reqID, rawPath string) protocol.BackstageResponse {
	resp := protocol.BackstageResponse{RequestID: reqID}
	absPath := normalizePath(strings.TrimSpace(rawPath))
	if absPath == "" {
		resp.Error = "path is required"
		return resp
	}
	if err := os.MkdirAll(absPath, 0o755); err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Path = absPath
	resp.Message = fmt.Sprintf("Created directory %s", absPath)
	return resp
}

func handleFSDelete(reqID, rawPath string) protocol.BackstageResponse {
	resp := protocol.BackstageResponse{RequestID: reqID}
	absPath := normalizePath(strings.TrimSpace(rawPath))
	if absPath == "" {
		resp.Error = "path is required"
		return resp
	}
	if isProtectedPath(absPath) {
		resp.Error = fmt.Sprintf("refusing to delete protected system path %q", absPath)
		return resp
	}
	// os.Remove deletes a single file or an empty directory (safer than RemoveAll for backstage click).
	if err := os.Remove(absPath); err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Path = absPath
	resp.Message = fmt.Sprintf("Deleted %s", absPath)
	return resp
}

func handleRegList(req protocol.BackstageRequest) protocol.BackstageResponse {
	resp := protocol.BackstageResponse{
		RequestID:  req.RequestID,
		RegHive:    strings.ToUpper(strings.TrimSpace(req.RegHive)),
		RegKeyPath: strings.Trim(strings.TrimSpace(strings.ReplaceAll(req.RegKeyPath, "/", `\`)), `\`),
	}
	if resp.RegHive == "" {
		resp.RegHive = "HKLM"
	}
	resolvedHive, subkeys, values, err := winreg.BrowseKey(resp.RegHive, resp.RegKeyPath, req.RegWow6432)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.RegResolvedHive = resolvedHive
	resp.RegSubkeys = subkeys
	resp.RegValues = values
	return resp
}

func handleRegOp(req protocol.BackstageRequest) protocol.BackstageResponse {
	resp := protocol.BackstageResponse{RequestID: req.RequestID}
	if req.RegOp == nil {
		resp.Error = "reg_op payload is required"
		return resp
	}
	msg, err := winreg.ExecuteLiveOp(*req.RegOp)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Message = msg
	return resp
}
