package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
)

func findPDC(entries []serviceEntry) (serviceEntry, bool) {
	for _, e := range entries {
		if e.Service == servicePDC {
			return e, true
		}
	}
	return serviceEntry{}, false
}

func cmdNodes() int {
	entries, err := lookupServices(3)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lookup failed: %v\n", err)
		return 2
	}
	fmt.Printf("%-8s %-8s %-6s %-6s\n", "SERVICE", "INSTANCE", "NODE", "PORT")
	for _, e := range entries {
		mark := ""
		if e.Service == servicePDC {
			mark = "  <- PDC"
		}
		fmt.Printf("%-8d %-8d %-6d %-6d%s\n", e.Service, e.Instance, e.Node, e.Port, mark)
	}
	fmt.Printf("\n%d services discovered\n", len(entries))
	return 0
}

func cmdList() int {
	entries, err := lookupServices(3)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lookup failed: %v\n", err)
		return 2
	}
	pdc, ok := findPDC(entries)
	if !ok {
		fmt.Fprintln(os.Stderr, "PDC service (36) not advertised on any node")
		return 3
	}
	fmt.Printf("PDC at node %d port %d\n", pdc.Node, pdc.Port)

	cl, err := newQmiClient(pdc.Node, pdc.Port, servicePDC)
	if err != nil {
		fmt.Fprintf(os.Stderr, "client: %v\n", err)
		return 2
	}
	defer cl.close()
	// QMI over QRTR needs no control-service CID allocation: libqmi's
	// allocate_client() is purely local bookkeeping. The modem identifies
	// this client by the source QRTR port.

	cfgs, err := pdcListConfigs(cl)
	if err != nil {
		fmt.Fprintf(os.Stderr, "list: %v\n", err)
		if len(cl.lastRaw) > 0 {
			fmt.Fprintf(os.Stderr, "raw response: % X\n", cl.lastRaw)
		}
		return 5
	}
	fmt.Printf("%d configurations\n", len(cfgs))
	for i, c := range cfgs {
		fmt.Printf("%3d  %s\n", i+1, c.String())
	}
	return 0
}

func cmdSel() int {
	entries, err := lookupServices(3)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lookup failed: %v\n", err)
		return 2
	}
	pdc, ok := findPDC(entries)
	if !ok {
		fmt.Fprintln(os.Stderr, "PDC service not advertised")
		return 3
	}
	cl, err := newQmiClient(pdc.Node, pdc.Port, servicePDC)
	if err != nil {
		fmt.Fprintf(os.Stderr, "client: %v\n", err)
		return 2
	}
	defer cl.close()

	active, pending, err := pdcSelectedConfig(cl)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sel: %v\n", err)
		if len(cl.lastRaw) > 0 {
			fmt.Fprintf(os.Stderr, "raw: % X\n", cl.lastRaw)
		}
		return 5
	}
	fmt.Printf("active  software config: %X\n", active)
	if len(pending) > 0 {
		fmt.Printf("pending software config: %X\n", pending)
	}
	return 0
}

func pdcClient() (*qmiClient, serviceEntry, error) {
	entries, err := lookupServices(3)
	if err != nil {
		return nil, serviceEntry{}, err
	}
	pdc, ok := findPDC(entries)
	if !ok {
		return nil, serviceEntry{}, fmt.Errorf("PDC service not advertised")
	}
	cl, err := newQmiClient(pdc.Node, pdc.Port, servicePDC)
	return cl, pdc, err
}

func parseID(s string) ([]byte, error) {
	clean := ""
	for _, c := range s {
		if c == ' ' || c == ':' || c == '-' {
			continue
		}
		clean += string(c)
	}
	id, err := hex.DecodeString(clean)
	if err != nil {
		return nil, err
	}
	if len(id) != 20 {
		return nil, fmt.Errorf("config id must be 20 bytes, got %d", len(id))
	}
	return id, nil
}

func cmdActivate(arg string) int {
	id, err := parseID(arg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bad id: %v\n", err)
		return 1
	}
	cl, _, err := pdcClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 2
	}
	defer cl.close()
	fmt.Printf("activating %X\n", id)
	if err := pdcActivate(cl, id); err != nil {
		fmt.Fprintf(os.Stderr, "activate failed: %v\n", err)
		if len(cl.lastRaw) > 0 {
			fmt.Fprintf(os.Stderr, "raw: % X\n", cl.lastRaw)
		}
		return 5
	}
	active, _, err := pdcSelectedConfig(cl)
	if err != nil {
		fmt.Printf("activated; could not re-read selection: %v\n", err)
		return 0
	}
	fmt.Printf("active now: %X\n", active)
	return 0
}

func cmdDelete(arg string) int {
	id, err := parseID(arg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bad id: %v\n", err)
		return 1
	}
	cl, _, err := pdcClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 2
	}
	defer cl.close()
	fmt.Printf("deleting %X\n", id)
	if err := pdcDelete(cl, id); err != nil {
		fmt.Fprintf(os.Stderr, "delete failed: %v\n", err)
		return 5
	}
	cfgs, err := pdcListConfigs(cl)
	if err != nil {
		fmt.Println("deleted; list failed:", err)
		return 0
	}
	fmt.Printf("%d configurations remain\n", len(cfgs))
	return 0
}

func cmdLoad(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read: %v\n", err)
		return 1
	}
	sum := sha1.Sum(data)
	id := sum[:]
	fmt.Printf("file %s (%d bytes)\nconfig id %X\n", path, len(data), id)

	cl, _, err := pdcClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 2
	}
	defer cl.close()
	if err := pdcLoad(cl, id, data); err != nil {
		fmt.Fprintf(os.Stderr, "load failed: %v\n", err)
		return 5
	}
	fmt.Println("load complete")
	cfgs, err := pdcListConfigs(cl)
	if err != nil {
		return 0
	}
	found := false
	for _, c := range cfgs {
		if bytes.Equal(c.ID, id) {
			found = true
		}
	}
	fmt.Printf("%d configurations; id present: %v\n", len(cfgs), found)
	return 0
}

// version is stamped at build time by GoReleaser (-X main.version=...).
var version = "dev"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: pdctl <nodes|probe|list|sel|activate|delete|load|version>")
		os.Exit(1)
	}
	var rc int
	switch os.Args[1] {
	case "version", "--version", "-v":
		fmt.Printf("pdctl %s\n", version)
	case "nodes":
		rc = cmdNodes()
	case "probe":
		rc = cmdProbe()
	case "list":
		rc = cmdList()
	case "sel":
		rc = cmdSel()
	case "activate":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: pdctl activate <config-id>")
			os.Exit(1)
		}
		rc = cmdActivate(os.Args[2])
	case "delete":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: pdctl delete <config-id>")
			os.Exit(1)
		}
		rc = cmdDelete(os.Args[2])
	case "load":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: pdctl load <file.mbn>")
			os.Exit(1)
		}
		rc = cmdLoad(os.Args[2])
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		rc = 1
	}
	os.Exit(rc)
}
