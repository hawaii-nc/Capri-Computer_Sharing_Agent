.PHONY: sync test e2e build release bench clean
VERSION := 0.9.0
sync:            ## copy the character into both apps
	cp capri-ui/capri.js capri-ui/world.js capri-host/ui/
	cp capri-ui/capri.js capri-ui/world.js capri-pi/capri/ui/
build: sync      ## host app for this computer
	cd capri-host && go build -trimpath -o ../dist/capri-host .
test: sync       ## unit tests, no hardware or containers needed
	cd capri-host && go vet ./... && go test -race ./...
	cd capri-pi && python3 -m pytest -q
e2e: sync        ## real host + real agent on this computer; needs Docker for most of it
	python3 -m pytest -q eval
bench: sync      ## timings, written to eval/results/
	python3 eval/bench.py
release: sync    ## host app for every OS (the macOS files built here have no menu-bar icon)
	mkdir -p dist
	cd capri-host && for t in linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/amd64 darwin/arm64; do \
	  os=$${t%/*}; arch=$${t#*/}; ext=; flags="-s -w"; [ $$os = windows ] && ext=.exe && flags="$$flags -H=windowsgui"; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$$flags" -o ../dist/capri-host-$$os-$$arch$$ext . || exit 1; done
clean:
	rm -rf dist
