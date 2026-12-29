package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/imports"
	"github.com/baba983/vscroxy/internal/postman"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/locales"
)

const backupFormat = brand.LibraryFormat

// Keep the on-disk schema separate from the import readers' local values.
type libraryBackup struct {
	Format       string              `json:"format"`
	Version      int                 `json:"version,omitzero"`
	Collections  []backupCollection  `json:"collections,omitempty"`
	Environments []backupEnvironment `json:"environments,omitempty"`
	Globals      map[string]string   `json:"globals,omitempty"`
}

type backupCollection struct {
	Name     string            `json:"name"`
	Requests []request.Request `json:"requests"`
	Folders  []request.Folder  `json:"folders,omitempty"`
}

type backupEnvironment struct {
	Name   string            `json:"name"`
	Values map[string]string `json:"values"`
}

func (a *app) libraryPlan() *importPlan {
	p := &importPlan{title: locales.LibraryBackup()}
	index := map[string]int{}
	for _, r := range a.requests {
		name := collectionRoot(r.Collection)
		i, ok := index[name]
		if !ok {
			i = len(p.Collections)
			index[name] = i
			p.Collections = append(p.Collections, imports.Collection{Name: name})
		}
		c := &p.Collections[i]
		c.Requests = append(c.Requests, r.Request)
	}
	for _, f := range libraryFolders(a.folders) {
		if i, ok := index[collectionRoot(f.Path)]; ok {
			p.Collections[i].Folders = append(p.Collections[i].Folders, f)
		}
	}
	for _, e := range a.envs {
		p.Environments = append(p.Environments, imports.Environment{Name: e.Name, Values: e.Vars})
	}
	if len(a.globals) > 0 {
		p.globals = &postman.Environment{Globals: true, Values: a.globals}
	}
	return p
}

func (p *importPlan) backupData() ([]byte, error) {
	b := libraryBackup{Format: backupFormat}
	for _, c := range p.Collections {
		b.Collections = append(b.Collections, backupCollection{c.Name, c.Requests, libraryFolders(c.Folders)})
	}
	for _, e := range p.Environments {
		b.Environments = append(b.Environments, backupEnvironment{e.Name, e.Values})
	}
	if p.globals != nil {
		b.Globals = p.globals.Values
	}
	data, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	return store.LibraryBackup.Write(data)
}

func readLibraryBackup(data []byte) (*importPlan, error) {
	data, err := store.LibraryBackup.Read(data)
	if err != nil {
		return nil, err
	}
	var b libraryBackup
	if err := json.Unmarshal(data, &b, json.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	invalid := errors.New(locales.InvalidLibraryBackup())
	if b.Format != backupFormat || b.Version == 0 {
		return nil, invalid
	}
	p := &importPlan{format: locales.LibraryBackup(), title: locales.LibraryBackup(), preserveLocal: true}
	for _, c := range b.Collections {
		if c.Name != cleanPath(c.Name) || strings.Contains(c.Name, "/") {
			return nil, invalid
		}
		for _, r := range c.Requests {
			if strings.TrimSpace(r.Name) == "" || collectionRoot(r.Collection) != c.Name || r.Collection != cleanPath(r.Collection) {
				return nil, invalid
			}
		}
		for _, f := range c.Folders {
			if f.Path == "" || collectionRoot(f.Path) != c.Name || f.Path != cleanPath(f.Path) {
				return nil, invalid
			}
		}
		p.Collections = append(p.Collections, imports.Collection{Name: c.Name, Requests: c.Requests, Folders: c.Folders})
	}
	for _, e := range b.Environments {
		if strings.TrimSpace(e.Name) == "" {
			return nil, invalid
		}
		p.Environments = append(p.Environments, imports.Environment{Name: e.Name, Values: e.Values})
	}
	if len(b.Globals) > 0 {
		p.globals = &postman.Environment{Globals: true, Values: b.Globals}
	}
	return p, nil
}

type shareFile struct {
	name string
	data []byte
}

func (p *importPlan) shareFiles() ([]shareFile, []string, error) {
	var files []shareFile
	var warnings []string
	add := func(name string, data []byte) {
		files = append(files, shareFile{fmt.Sprintf("%03d-%s", len(files)+1, cleanDownloadName(name)), data})
	}
	for _, c := range p.Collections {
		name := c.Name
		if name == "" {
			name = locales.Unfiled()
			c.Requests = slices.Clone(c.Requests)
			for i := range c.Requests {
				c.Requests[i].Collection = name
			}
		}
		data, notes, err := postman.WriteCollection(name, c.Requests, c.Folders)
		if err != nil {
			return nil, nil, err
		}
		warnings = append(warnings, notes...)
		add(name+".postman_collection.json", data)
	}
	for _, e := range p.Environments {
		data, err := postman.WriteEnvironment(e.Name, e.Values, false)
		if err != nil {
			return nil, nil, err
		}
		add(e.Name+".postman_environment.json", data)
	}
	if p.globals != nil {
		data, err := postman.WriteEnvironment("globals", p.globals.Values, true)
		if err != nil {
			return nil, nil, err
		}
		add("workspace.postman_globals.json", data)
	}
	return files, uniqueWarnings(warnings), nil
}

func shareArchive(files []shareFile, options exportOptions) ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range files {
		data, err := redactExport(f.data, options)
		if err != nil {
			return nil, err
		}
		entry, err := w.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err = entry.Write(data); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Parse every member before offering confirmation. ZIP contents are never
// extracted to disk, and nested archives aren't accepted.
func readLocalImports(ctx context.Context, paths []string, password string) (*importPlan, error) {
	batch := &importPlan{title: locales.ImportCenter(), format: locales.BatchTransfer()}
	remaining := int64(transferBytes)
	count := 0
	add := func(name string, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		count++
		if count > 1000 {
			return errors.New(locales.TransferLimit())
		}
		p, err := readImport(data, name)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(name), err)
		}
		if count == 1 {
			batch.format = p.format
		} else if batch.format != p.format {
			batch.format = locales.BatchTransfer()
		}
		batch.preserveLocal = batch.preserveLocal || p.preserveLocal
		batch.Collections = append(batch.Collections, p.Collections...)
		batch.Environments = append(batch.Environments, p.Environments...)
		batch.Warnings = append(batch.Warnings, p.Warnings...)
		if p.globals != nil {
			if batch.globals == nil {
				batch.globals = p.globals
			} else {
				for k, v := range p.globals.Values {
					if _, ok := batch.globals.Values[k]; ok {
						return errors.New(locales.DuplicateGlobalKeys())
					}
					batch.globals.Values[k] = v
				}
				batch.globals.Warnings = append(batch.globals.Warnings, p.globals.Warnings...)
			}
		}
		return nil
	}
	read := func(r io.ReadCloser) ([]byte, error) {
		defer r.Close()
		data, err := io.ReadAll(io.LimitReader(r, remaining+1))
		remaining -= int64(len(data))
		if remaining < 0 {
			return nil, errors.New(locales.TransferLimit())
		}
		return data, err
	}
	for _, name := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		data, err := read(f)
		if err != nil {
			return nil, err
		}
		if bytes.HasPrefix(data, []byte(backupFormat+"\x00")) || strings.EqualFold(filepath.Ext(name), ".backup") {
			data, err = openBackup(data, password)
			if err != nil {
				return nil, err
			}
		}
		if !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
			if len(paths) == 1 {
				return readImport(data, name)
			}
			if err := add(name, data); err != nil {
				return nil, err
			}
			continue
		}
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, entry := range z.File {
			if entry.FileInfo().IsDir() {
				continue
			}
			if !strings.EqualFold(filepath.Ext(entry.Name), ".json") {
				return nil, errors.New(locales.ImportNotASupportedFile())
			}
			r, err := entry.Open()
			if err != nil {
				return nil, err
			}
			member, err := read(r)
			if err != nil {
				return nil, err
			}
			if err := add(entry.Name, member); err != nil {
				return nil, err
			}
		}
	}
	return batch, nil
}
