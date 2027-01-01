# Checks for the whole repository. Each component also has its own Makefile.
SHELLCHECK := koalaman/shellcheck:stable@sha256:c9a9cafadb136460fb5a362f6d111427486be1762adb3493d80a56a53c1cc00f
GITLEAKS := zricethezav/gitleaks@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f
GO_FOLDERS := data-meter fleet-schedule

.PHONY: check secrets vulnerabilities
check: # scripts, compose files, links, and our own rules
	docker run --rm -v "$(CURDIR):/mnt:ro" $(SHELLCHECK) -e SC2086,SC2016 $$(git ls-files -co --exclude-standard '*.sh')
	python3 scripts/check-repo.py

secrets: # tokens or passwords committed by accident
	docker run --rm -v "$(CURDIR):/repo:ro" $(GITLEAKS) git /repo --no-banner --redact

vulnerabilities: # known security holes in the Go code
	tool=$$(mktemp -d) && GOBIN=$$tool go install golang.org/x/vuln/cmd/govulncheck@latest && \
	for folder in $(GO_FOLDERS); do (cd $$folder && GOOS=linux $$tool/govulncheck ./...) || exit 1; done
