STANDARDS_DIR ?= $(wildcard $(CURDIR)/../go-standards)
include standard.mk

.PHONY: fuzz

# Fuzz the raw index, mapping and each independent CLI parser (TST-4).
fuzz:
	$(GO) test -run='^$$' -fuzz='^FuzzContent$$' -fuzztime=10s -parallel=4 .
	$(GO) test -run='^$$' -fuzz='^FuzzCursor$$' -fuzztime=10s -parallel=4 .
	$(GO) test -run='^$$' -fuzz='^FuzzView$$' -fuzztime=10s -parallel=4 .
	$(GO) test -run='^$$' -fuzz='^FuzzCoverage$$' -fuzztime=10s -parallel=4 .
	$(GO) test -run='^$$' -fuzz='^FuzzClean$$' -fuzztime=10s -parallel=4 ./terminal
	$(GO) test -run='^$$' -fuzz='^FuzzField$$' -fuzztime=10s -parallel=4 ./field
	$(GO) test -run='^$$' -fuzz='^FuzzConfig$$' -fuzztime=10s -parallel=4 ./config
	$(GO) test -run='^$$' -fuzz='^FuzzTable$$' -fuzztime=10s -parallel=4 ./table
