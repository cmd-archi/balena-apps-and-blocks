"""Checks the promises this repository makes, so that nobody has to remember them.

Run it with: make check
"""
import pathlib
import re
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
problems = []


def files(pattern):
    names = subprocess.run(
        ["git", "ls-files", "-co", "--exclude-standard", pattern],
        cwd=ROOT, capture_output=True, text=True, check=True,
    ).stdout.split("\n")
    return [ROOT / name for name in names if name and (ROOT / name).exists()]


def problem(file, text):
    problems.append(f"{file.relative_to(ROOT)}: {text}")


# Every base image is locked to a fingerprint.
for file in files("*Dockerfile"):
    stages = {"scratch"}
    for image, name in re.findall(r"^FROM (\S+)(?: AS (\S+))?", file.read_text(), re.M):
        if image not in stages and "@sha256:" not in image:
            problem(file, f"add the fingerprint of {image}")
        stages.add(name)

# So is every GitHub action.
for file in files(".github/workflows/*.yml"):
    for action in re.findall(r"uses: (\S+)", file.read_text()):
        if not re.search(r"@[0-9a-f]{40}$", action):
            problem(file, f"use the full commit of {action}")

# Everything that goes to a device works on balena, and drops the permissions it can.
for file in files("*docker-compose.yml"):
    if "test" in file.parts:
        continue
    text = file.read_text()
    result = subprocess.run(
        ["scripts/check-balena-compose.sh", file], cwd=ROOT, capture_output=True, text=True
    )
    if result.returncode:
        problem(file, result.stderr.strip())
    services = len(re.findall(r"^    build:", text, re.M))
    for setting in ("no-new-privileges:true", "cap_drop:"):
        if text.count(setting) < services:
            problem(file, f"every service needs {setting}")
    if "privileged: true" in text:
        problem(file, "do not use privileged: true")

# Every component explains itself, and says who made it.
for folder in sorted(ROOT.glob("*/")):
    readme = folder / "README.md"
    if not readme.exists():
        continue
    if not (folder / "NOTICE").exists():
        problem(folder, "has no NOTICE")
    for heading in ("## If it does not work", "## Credit and licence"):
        if heading not in readme.read_text():
            problem(readme, f"has no part called '{heading[3:]}'")

# Every app and block has what balenaHub shows: a picture and a short description.
for file in files("*balena.yml"):
    about = re.search(r"^description: (.+)$", file.read_text(), re.M)
    if not about or len(about[1]) > 120:
        problem(file, "needs a description of at most 120 letters")
    if "\npost-provisioning: |\n" not in file.read_text():
        problem(file, "needs a post-provisioning part, which balenaHub shows as the description")
    version = re.search(r"^version: (.+)$", file.read_text(), re.M)[1]
    changes = file.parent / "CHANGELOG.md"
    if not changes.exists() or f"\n## {version}\n" not in changes.read_text():
        problem(changes, f"needs a part called {version}, which balenaHub shows as the release notes")
    if not (file.parent / "logo.svg").exists():
        problem(file.parent, "has no logo.svg")

# Links between our own pages lead somewhere.
for file in files("*.md"):
    for link in re.findall(r"\]\(([^)#\s]+)[^)]*\)", file.read_text()):
        if "://" not in link and not link.startswith("mailto:") and not (file.parent / link).exists():
            problem(file, f"broken link to {link}")

for text in problems:
    print(text, file=sys.stderr)
print(f"{len(problems)} problems" if problems else "ok: everything checks out")
sys.exit(bool(problems))
