LINUX_ARCHES := amd64 arm64 arm mips mipsle
LINUX_TARGETS := $(addprefix build-linux-,$(LINUX_ARCHES))

.PHONY: all build build-linux $(LINUX_TARGETS) build-linux-armv7 clean test test-offline

all: build

build:
	sh scripts/build.sh native

build-linux:
	sh scripts/build.sh $(LINUX_ARCHES)

$(LINUX_TARGETS): build-linux-%:
	sh scripts/build.sh $*

build-linux-armv7: build-linux-arm

test:
	go test -v ./...

test-offline:
	sh scripts/test-offline.sh

clean:
	@rm -f miru miru-linux-*
