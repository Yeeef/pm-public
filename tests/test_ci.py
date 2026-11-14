"""The CI workflows' own logic: which changes run the release build test (pm-release-build.yml's push and
pull_request path lists equal, naming what can alter the release build), the Go test job's package list (make
go-test-but-work failing when go list fails) and go_shards.py's shards, go_changes.py's skip of the Go jobs' work on a
PR no Go job reads (each job still running on every PR) and its selection of the test packages a PR's changes can
affect, which the go test targets take as SELECTED, pm-go.yml's macOS jobs running once a week and not on a PR, every
restore of pm-go.yml's Go caches, the parity eval's scenario count, and the release on a push to main (its jobs, their
tokens, main_ci.py, and the scripts of its plan and tag steps, run against a local bare origin and a fake gh), every
job's guard naming the repo it runs in, and the mirror to Yeeef/pm-public (mirror.yml, push_public.sh against a bare
origin, the publish job's release/publish.sh against a fake gh). The expected results come from what each job is
for, on fake tools built here."""

from __future__ import annotations

import ast
import importlib.util
import json
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path

import pytest
from conftest import REAL

PM_DIR = Path(__file__).resolve().parents[1]


def paths_lists(workflow: Path) -> dict[str, list[str]]:
    """Each trigger's `paths:` list in a workflow: the `- ` items under it, by the trigger they sit under."""
    lists: dict[str, list[str]] = {}
    trigger, inside = None, False
    for line in workflow.read_text().splitlines():
        if m := re.match(r"^  (\w+):", line):
            trigger, inside = m[1], False
        elif re.match(r"^    paths:", line):
            inside = True
            lists[trigger] = []
        elif inside and (m := re.match(r"^      - (\S+)", line)):
            lists[trigger].append(m[1])
        elif inside:
            inside = False
    return lists


def test_the_release_build_runs_on_every_change_to_what_pm_version_runs():
    """`pm version` of the built binary goes through main (cmd/pm) and the launcher (internal/launch) before the version
    stamp (internal/buildinfo): a change to any of them can break the release build's check, so each runs it, on a pull
    request and on a push alike."""
    lists = paths_lists(PM_DIR / ".github/workflows/pm-release-build.yml")
    assert set(lists) == {"pull_request", "push"}
    assert lists["pull_request"] == lists["push"]
    for path in ("release/**", "install.sh", "go.mod", "go.sum", "internal/buildinfo/**", "cmd/pm/**",
                 "internal/launch/**", "tests/test_release.py", ".github/workflows/pm-release-build.yml"):
        assert path in lists["push"], path


def test_the_parity_eval_runs_every_scenario_at_once_and_its_docs_count_them():
    """make test-live-parity gives each scenario a worker, so a run takes as long as its slowest scenario, and the eval's
    docstring names how many there are: both follow the scenarios pytest collects, which a new scenario changes."""
    res = subprocess.run([sys.executable, "-m", "pytest", "--collect-only", "-q", "-p", "no:xdist",
                          "tests/test_agent_parity_live.py"], cwd=PM_DIR, capture_output=True, text=True, check=False)
    scenarios = [line for line in res.stdout.splitlines() if "::" in line]
    assert res.returncode == 0 and scenarios, res.stdout + res.stderr
    target = re.search(r"^test-live-parity:.*\n\t(.*)$", (PM_DIR / "Makefile").read_text(), re.M)
    assert target and re.search(r" -n (\d+) ", target[1])[1] == str(len(scenarios)), target
    doc = ast.get_docstring(ast.parse((PM_DIR / "tests/test_agent_parity_live.py").read_text()))
    counts = re.findall(r"\b[Tt]he (\d+) scenarios", doc)
    assert counts == [str(len(scenarios))], counts


def fake_go(tmp_path: Path, list_fails: bool) -> dict[str, str]:
    """A `go` on PATH whose `list` prints three packages (and fails after them when list_fails) and whose `test` logs
    its arguments."""
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    (bin_dir / "go").write_text(f"""#!/bin/sh
case "$1" in
  list) printf 'm/a\\nm/internal/work\\nm/b\\n'; {"echo 'go: broken' >&2; exit 1" if list_fails else "exit 0"} ;;
  test) echo "$@" >> {tmp_path}/test.log ;;
esac
""")
    (bin_dir / "go").chmod(0o755)
    return {**os.environ, "PATH": f"{bin_dir}:{os.environ['PATH']}"}


def test_go_test_but_work_fails_when_go_list_fails_and_tests_nothing(tmp_path):
    broken = tmp_path / "broken"
    broken.mkdir()
    res = subprocess.run(["make", "-s", "go-test-but-work"], cwd=PM_DIR, env=fake_go(broken, True),
                         capture_output=True, text=True, check=False)
    assert res.returncode != 0
    assert "go: broken" in res.stderr
    assert not (broken / "test.log").exists()

    # folded: test_go_test_but_work_tests_every_package_but_the_work_store
    ok = tmp_path / "ok"
    ok.mkdir()
    res = subprocess.run(["make", "-s", "go-test-but-work"], cwd=PM_DIR, env=fake_go(ok, False),
                         capture_output=True, text=True, check=False)
    assert res.returncode == 0, res.stderr
    assert (ok / "test.log").read_text() == "test -trimpath -tags gms_pure_go -ldflags=-w m/a m/b\n"


def test_the_go_test_targets_run_only_their_selected_packages_and_fail_on_a_missing_selection(tmp_path):
    """SELECTED, as pm-go.yml sets it on a pull request: a target with none of its packages selected runs no go and
    passes; go-test-but-work tests the selected packages but internal/work; a missing file fails before any go runs."""
    selected = tmp_path / "selected"
    selected.write_text("./internal/site\n.\n")
    env = fake_go(tmp_path, False)

    def make(target, file=selected):
        log = tmp_path / "test.log"
        log.unlink(missing_ok=True)
        res = subprocess.run(["make", "-s", target], cwd=PM_DIR, capture_output=True, text=True, check=False,
                             env={**env, "SELECTED": str(file)})
        return res.returncode, res.stdout + res.stderr, log.read_text() if log.exists() else ""

    for target in ("go-test-work", "go-test-race", "go-test-work-macos"):
        code, out, log = make(target)
        assert (code, log) == (0, ""), out
        assert "internal/work is not selected" in out, out
    code, out, log = make("go-test-but-work")
    assert (code, log) == (0, "test -trimpath -tags gms_pure_go -ldflags=-w ./internal/site .\n"), out
    selected.write_text("./internal/work\n")
    code, out, log = make("go-test-but-work")
    assert (code, log) == (0, ""), out
    assert "no package selected" in out, out
    selected.write_text("./internal/service\n")
    code, out, log = make("go-test-race-service")
    assert (code, log) == (0, "test -race -tags gms_pure_go -ldflags=-w ./internal/service\n"), out
    for target in ("go-test-work", "go-test-but-work"):
        code, out, log = make(target, tmp_path / "missing")
        assert code != 0 and log == "", (target, out)


SHARDS = PM_DIR / ".github/scripts/go_shards.py"


def fake_test_binary(tmp_path: Path, tests: list[str], skip: str = "", fail: str = "") -> Path:
    """A `go test -c` binary's stand-in: -test.list prints the tests its pattern matches; -test.run runs the ones its
    `^(a|b)$` names, logging each, and reports PASS for each but `skip` (no report) and `fail` (FAIL, exit 1), after
    output of its own left unterminated, and a subtest's PASS."""
    binary = tmp_path / "pkg.test"
    binary.write_text(f"""#!/bin/sh
case "$1" in
  -test.list) printf '%s\\n' {" ".join(tests)} | grep -E "$2" || true ;;
  *) while [ $# -gt 0 ]; do [ "$1" = -test.run ] && re="$2"; shift; done
     rc=0
     for t in $(printf '%s' "$re" | sed 's/^^(//; s/)[$]$//' | tr '|' ' '); do
       echo "$t" >> {tmp_path}/ran.log
       if [ "$t" = "{fail}" ]; then echo "--- FAIL: $t (0.10s)"; rc=1
       elif [ "$t" != "{skip}" ]; then printf 'progress, unterminated'; echo "--- PASS: $t (0.10s)"
         echo "    --- PASS: $t/sub (0.00s)"; fi
     done
     exit $rc ;;
esac
""")
    binary.chmod(0o755)
    return binary


def run_shards(tmp_path: Path, binary: Path, seconds: str, *args: str) -> subprocess.CompletedProcess:
    (tmp_path / "seconds.txt").write_text(seconds)
    return subprocess.run(["python3", str(SHARDS), "--shards", "2", *args, str(binary), str(tmp_path),
                           str(tmp_path / "seconds.txt")], capture_output=True, text=True, check=False)


def test_go_shards_runs_every_test_once_across_the_shards(tmp_path):
    tests = ["TestA", "TestB", "TestC", "TestRacingD"]
    binary = fake_test_binary(tmp_path, tests)
    res = run_shards(tmp_path, binary, "TestA 5\nTestB 1\nTestC 1\nTestRacingD 3\n")
    assert res.returncode == 0, res.stdout + res.stderr
    assert sorted((tmp_path / "ran.log").read_text().split()) == tests
    assert "4 tests in 2 shards" in res.stdout
    (tmp_path / "ran.log").unlink()
    res = run_shards(tmp_path, binary, "TestA 5\nTestB 1\nTestC 1\nTestRacingD 3\n", "--run", "Racing|TestB")
    assert res.returncode == 0, res.stdout + res.stderr
    assert sorted((tmp_path / "ran.log").read_text().split()) == ["TestB", "TestRacingD"]
    (tmp_path / "ran.log").unlink()
    res = run_shards(tmp_path, binary, "TestA 5\nTestB 1\nTestC 1\nTestRacingD 3\n", "--skip", "Racing|TestB")
    assert res.returncode == 0, res.stdout + res.stderr
    assert sorted((tmp_path / "ran.log").read_text().split()) == ["TestA", "TestC"]


def test_go_shards_refuses_a_test_with_no_measured_seconds_or_a_stale_one_and_runs_nothing(tmp_path):
    binary = fake_test_binary(tmp_path, ["TestA", "TestNew"])
    res = run_shards(tmp_path, binary, "TestA 1\nTestGone 2\n")
    assert res.returncode == 1
    assert "TestNew has no measured seconds" in res.stderr
    assert "TestGone in" in res.stderr and "is no test of" in res.stderr
    assert "make go-test-work UPDATE=1" in res.stderr
    assert not (tmp_path / "ran.log").exists()


def test_go_shards_refuses_a_run_or_skip_name_that_matches_no_top_level_test_and_runs_nothing(tmp_path):
    binary = fake_test_binary(tmp_path, ["TestARacingB", "TestC"])
    res = run_shards(tmp_path, binary, "TestARacingB 1\nTestC 1\n", "--run", "Racing|Eight|TestC|Gone")
    assert res.returncode == 1
    assert "--run name Eight matches no top-level test" in res.stderr
    assert "--run name Gone matches no top-level test" in res.stderr
    assert "Racing matches" not in res.stderr and "TestC matches" not in res.stderr
    res = run_shards(tmp_path, binary, "TestARacingB 1\nTestC 1\n", "--run", "TestC/sub")
    assert res.returncode == 1
    assert "must be test names joined by |" in res.stderr
    res = run_shards(tmp_path, binary, "TestARacingB 1\nTestC 1\n", "--skip", "Racing|Gone")
    assert res.returncode == 1 and "--skip name Gone matches no top-level test" in res.stderr
    assert not (tmp_path / "ran.log").exists()


def test_go_shards_fails_on_a_failing_test_and_on_a_test_that_reports_nothing(tmp_path):
    seconds = "TestA 1\nTestB 1\nTestC 1\n"
    res = run_shards(tmp_path, fake_test_binary(tmp_path, ["TestA", "TestB", "TestC"], fail="TestB"), seconds)
    assert res.returncode == 1
    assert "--- FAIL: TestB" in res.stdout
    res = run_shards(tmp_path, fake_test_binary(tmp_path, ["TestA", "TestB", "TestC"], skip="TestC"), seconds)
    assert res.returncode == 1
    assert "these tests reported no PASS or SKIP: TestC" in res.stdout


def test_go_shards_update_rewrites_the_seconds_from_a_run_of_every_test(tmp_path):
    binary = fake_test_binary(tmp_path, ["TestB", "TestA"])
    res = run_shards(tmp_path, binary, "", "--update")
    assert res.returncode == 0, res.stdout + res.stderr
    assert (tmp_path / "seconds.txt").read_text() == "TestA 0.10\nTestB 0.10\n"


GO_CHANGES = PM_DIR / ".github/scripts/go_changes.py"
spec = importlib.util.spec_from_file_location("go_changes", GO_CHANGES)
go_changes = importlib.util.module_from_spec(spec)
spec.loader.exec_module(go_changes)


def test_go_changes_skips_the_go_jobs_only_for_docs_and_harness_python_that_no_go_file_reads():
    go_files = {"internal/a/a_test.go": 'x := filepath.Abs("../../tests/fake_x.py")\n'
                                        'y := filepath.Join("..", "..", "AGENTS.md")\n',
                "assets_test.go": 'os.ReadFile("website/data.json")\n'}
    affected = lambda *changed: go_changes.go_affected(list(changed), go_files)[0]  # noqa: E731
    assert not affected("README.md", "CLAUDE.md", "tests/test_pm.py", "tests/conftest.py", "release/merge_ready.py",
                        "website/index.html")
    for read in ("tests/fake_x.py", "AGENTS.md", "website/data.json"):  # up from a package, joined, or from the root
        assert affected("tests/test_pm.py", read), read
    for go in ("internal/a/a.go", "go.mod", "Makefile", "prime.md", "CHANGELOG.md", "changelog.d/x.md",
               "tests/render-pages/main.go", "tests/cases.json", ".github/workflows/pm-go.yml"):
        assert affected("tests/test_pm.py", go), go
    assert affected()  # no change found: nothing is skipped
    real = {f: (PM_DIR / f).read_text() for f in subprocess.run(
        ["git", "ls-files", "*.go"], cwd=PM_DIR, capture_output=True, text=True, check=True).stdout.split()}
    assert go_changes.go_affected(["tests/fake_sched.py"], real)[0]  # internal/service's lifecycle test runs it
    # README.md is in NO_GO, but the root package's assets_test.go names "README.md" (changelog.d's), which reads as the
    # root's: a README-only PR runs the Go jobs, conservatively
    assert go_changes.go_affected(["README.md"], real) == (True, "README.md is read by a Go file")
    assert not go_changes.go_affected(["tests/test_ci.py", "AGENTS.md"], real)[0]


def test_go_changes_reads_a_pull_requests_merge_commit_and_runs_every_job_on_a_push(tmp_path):
    repo = tmp_path / "repo"
    repo.mkdir()

    def git(*args):
        subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@t", *args], cwd=repo, check=True,
                       capture_output=True)

    def run(event):
        out = tmp_path / "out"
        out.write_text("")
        r = subprocess.run([sys.executable, str(GO_CHANGES)], cwd=repo, capture_output=True, text=True, check=False,
                           env={**os.environ, "GITHUB_EVENT_NAME": event, "GITHUB_OUTPUT": str(out)})
        return r.returncode, out.read_text(), r.stdout + r.stderr

    git("init", "-q", "-b", "main")
    (repo / "a.go").write_text("package a\n")
    git("add", "."), git("commit", "-qm", "base")
    code, out, log = run("pull_request")
    assert code != 0 and out == "", log  # no first parent: a checkout too shallow fails, nothing guessed
    git("checkout", "-qb", "pr")
    (repo / "tests").mkdir()
    (repo / "tests/test_x.py").write_text("x = 1\n")
    git("add", "."), git("commit", "-qm", "pr")
    code, out, log = run("pull_request")  # the PR's head, one parent: its last commit is not the PR's changes
    assert code != 0 and out == "" and "merge commit" in log, log
    git("checkout", "-q", "main"), git("merge", "-q", "--no-ff", "-m", "merge", "pr")  # as refs/pull/N/merge is
    assert run("pull_request")[:2] == (0, "go=false\n")
    assert run("push")[:2] == (0, "go=true\n")
    git("checkout", "-q", "pr")
    (repo / "a.go").write_text("package a // changed\n")
    git("commit", "-qam", "go"), git("checkout", "-q", "main"), git("merge", "-q", "--no-ff", "-m", "m2", "pr")
    assert run("pull_request")[:2] == (0, "go=true\n")


def test_go_changes_select_runs_the_test_packages_a_change_can_affect_and_everything_for_one_it_cannot_place():
    """A graph built here: store (a library) linked by the tests of work and cli; site linked by cli's alone; root
    embeds prime.md and is linked by hooks; svc's test names ../../tests/fake.py; root's tests read every .go file
    (go_changes.SOURCE_READERS)."""
    P = go_changes.Package  # noqa: N806
    pkgs = {
        ".": P(".", {"assets.go": "//go:embed prime.md"}, {"size_test.go": 'strings.HasSuffix(p, ".go")'},
               ["prime.md", "prompts/a.txt"], links={"."}),
        "internal/store": P("internal/store", {"s.go": ""}),
        "internal/work": P("internal/work", {"w.go": ""}, {"w_test.go": ""}, links={"internal/work", "internal/store"}),
        "internal/site": P("internal/site", {"site.go": ""}, {"site_test.go": ""}, test_embeds=["golden/*.html"],
                           links={"internal/site"}),
        "internal/cli": P("internal/cli", {"cli.go": ""}, {"cli_test.go": ""},
                          links={"internal/cli", "internal/site", "internal/store", "internal/work"}),
        "internal/hooks": P("internal/hooks", {"h.go": ""}, {"h_test.go": ""}, links={"internal/hooks", "."}),
        "internal/svc": P("internal/svc", {"svc.go": ""}, {"svc_test.go": 'filepath.Abs("../../tests/fake.py")'},
                          links={"internal/svc"}),
    }

    def chosen(*changed):
        return go_changes.select(list(changed), pkgs)[0]

    # a store change runs every test binary linking store, and the root's, which reads every .go file
    assert chosen("internal/store/s.go") == {".", "internal/work", "internal/cli"}
    # a site-only change does not run internal/work's tests
    assert chosen("internal/site/site.go") == {".", "internal/site", "internal/cli"}
    assert chosen("internal/site/site_test.go") == {".", "internal/site"}  # a test file: its own package's binary
    # testdata and a test-only embed run the reader's tests; an embedded file runs every binary linking its package
    assert chosen("internal/site/testdata/x.json") == {"internal/site"}
    assert chosen("internal/site/golden/a.html") == {"internal/site"}
    assert chosen("prime.md") == chosen("prompts/a.txt") == {".", "internal/hooks"}
    assert chosen("tests/fake.py") == {"internal/svc"}  # named by a path from the package's directory
    assert chosen("AGENTS.md", "tests/test_pm.py") == set()  # NO_GO files no Go file names
    # what the selector cannot place, and go.mod or go.sum, run every package
    for path in ("Makefile", ".github/workflows/pm-go.yml", "prompts/new.txt", "internal/gone/x.go", "go.mod", "go.sum"):
        assert chosen("internal/site/site.go", path) is go_changes.ALL, path
    assert chosen() is go_changes.ALL  # no change found

    # a package whose tests read Go source must be in SOURCE_READERS, and one listed must still read it
    pkgs["internal/svc"].test_files["parse_test.go"] = 'import "go/parser"'
    errors = go_changes.source_reader_errors(pkgs)
    assert any(e.startswith("internal/svc: its tests read Go source") for e in errors), errors
    assert any(e.startswith("internal/item: in SOURCE_READERS") for e in errors), errors


def test_go_changes_select_on_this_repo_follows_its_import_graph_and_its_readers(monkeypatch):
    # go list loads every dependency's source: from the user's module cache, which conftest's temp HOME hides
    real = {k: v for k, v in {**os.environ, "HOME": REAL["HOME"], "XDG_CONFIG_HOME": REAL["XDG_CONFIG_HOME"]}.items()
            if v}
    for var in ("GOCACHE", "GOMODCACHE"):
        monkeypatch.setenv(var, subprocess.run(["go", "env", var], env=real, capture_output=True, text=True,
                                               check=True).stdout.strip())
    pkgs = go_changes.go_list(PM_DIR)
    assert go_changes.source_reader_errors(pkgs) == []

    def chosen(*changed):
        return go_changes.select(list(changed), pkgs)[0]

    store = chosen("internal/work/sync.go")  # internal/cli, config, hooks, install and service import internal/work
    assert {"internal/work", "internal/cli", "internal/config", "internal/hooks", "internal/install",
            "internal/service"} <= store
    assert not store & {"internal/site", "internal/records", "internal/design"}, store
    for path in ("internal/site/site.go", "internal/records/records.go", "internal/hooks/prime.go",
                 "internal/install/pieces.go", "internal/site/testdata/serve/filled.html"):
        assert "internal/work" not in chosen(path), path  # TestTheItemReadersLinkNoDolt holds site's and records'
    assert "internal/site" in chosen("internal/site/testdata/serve/filled.html")
    assert "internal/hooks" in chosen("prime.md")  # embedded by the root package, which hooks imports
    assert "internal/launch" in chosen("changelog.d/x.md")  # an embedded directory's file
    assert "internal/service" in chosen("tests/fake_sched.py")  # internal/service's lifecycle test runs it
    assert "internal/work" in chosen("internal/work/testdata/bd-export.jsonl")
    for path in ("go.mod", "Makefile", ".github/scripts/work-test-seconds.txt", ".pm/hooks/post-checkout"):
        assert chosen(path) is go_changes.ALL, path
    assert chosen("AGENTS.md", "tests/test_pm.py") == set()


def test_go_changes_select_writes_a_pull_requests_packages_and_every_package_on_a_push(tmp_path):
    """A module built here, with no dependency to fetch: lib (no tests), a (imports lib), b (reads testdata), and
    SOURCE_READERS' packages, whose tests read Go source."""
    repo = tmp_path / "repo"

    def git(*args):
        subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@t", *args], cwd=repo, check=True,
                       capture_output=True)

    def write(path, text):
        (repo / path).parent.mkdir(parents=True, exist_ok=True)
        (repo / path).write_text(text)

    def run(event, *args):
        r = subprocess.run([sys.executable, str(GO_CHANGES), "select", ".go/selected", *args], cwd=repo,
                           capture_output=True, text=True, check=False,
                           env={**os.environ, "GITHUB_EVENT_NAME": event, "GOFLAGS": "-mod=mod"})
        out = repo / ".go/selected"
        return r.returncode, out.read_text() if out.exists() else None, r.stdout + r.stderr

    repo.mkdir()
    write("go.mod", "module m\n\ngo 1.21\n")
    write("lib/lib.go", "package lib\n\nfunc X() int { return 1 }\n")
    write("a/a.go", "package a\n")
    write("a/a_test.go", 'package a\n\nimport (\n\t"testing"\n\n\t"m/lib"\n)\n\nfunc TestA(t *testing.T) { _ = lib.X() }\n')
    write("b/b_test.go", "package b\n\nimport \"testing\"\n\nfunc TestB(t *testing.T) {}\n")
    write("b/testdata/x.txt", "x\n")
    for d in (".", "internal/item", "internal/cli"):
        write(f"{d}/src_test.go", f'package {Path(d).name or "m"}\n\nimport "testing"\n\n// keeps ".go" files\n'
                                  'func TestSrc(t *testing.T) {}\n')
    git("init", "-q", "-b", "main"), git("add", "."), git("commit", "-qm", "base")
    assert run("push")[:2] == (0, ".\n./a\n./b\n./internal/cli\n./internal/item\n")
    # lib's change runs a, which links it, and the root's and internal/item's tests, which read every .go file
    for n, (path, want) in enumerate((("lib/lib.go", ".\n./a\n./internal/item\n"), ("b/testdata/x.txt", "./b\n"))):
        git("checkout", "-qb", f"pr{n}", "main")
        write(path, (repo / path).read_text() + "// changed\n")
        git("commit", "-qam", "pr"), git("checkout", "-q", "main")
        git("merge", "-q", "--no-ff", "-m", "merge", f"pr{n}")  # as refs/pull/N/merge is
        code, out, log = run("pull_request")
        assert (code, out) == (0, want), log
        git("reset", "-q", "--hard", "HEAD^1")
    code, out, log = run("pull_request")  # main's own commit, one parent: not a PR's merge commit
    assert code != 0 and "merge commit" in log, log


def steps(workflow: Path) -> list[str]:
    """Each step's text in a workflow, in order: the lines from one `      - ` step to the next."""
    return re.findall(r"^      - .*?(?=^      - |^  \S|\Z)", workflow.read_text(), re.M | re.S)


@pytest.mark.parametrize("workflow", ["pm-go.yml", "pm-lint.yml"])
def test_a_go_job_skips_its_steps_after_the_change_check_and_still_runs_on_every_pr(workflow):
    """The Go jobs run on every pull request, so merge_ready.py requires their checks; a PR whose changes no Go job
    reads skips every step after the check: each one carries its output, or needs a step that does to have run."""
    path = PM_DIR / ".github/workflows" / workflow
    assert re.search(r"^  pull_request:\n  push:\n", path.read_text(), re.M)  # no paths: every PR runs it
    go = "steps.changes.outputs.go == 'true'"
    gated: set[str] = set()
    for body in steps(path):
        if "uses: actions/checkout" in body and gated:  # the next job: pm-lint.yml's Python job, which always runs
            break
        if "id: changes" in body or "uses: actions/checkout" in body:
            continue
        cond = re.search(r"^        if: (.*(?:\n          .*)*)", body, re.M)
        after = {m[1] for m in re.finditer(r"steps\.(\w+)\.(?:outcome|outputs\.[\w-]+ != '')", cond[1])} if cond else set()
        assert cond and (go in cond[1] or after & gated), body  # a skipped step's outcome is skipped, its outputs ''

        if sid := re.search(r"^        id: (\S+)", body, re.M):
            gated.add(sid[1])
    assert "go" in gated and ("suite" in gated) == (workflow == "pm-go.yml")


def test_pm_go_runs_linux_on_every_pr_and_push_and_macos_once_a_week():
    """The owner asked for the macOS jobs once a week, not on every PR and push: job macos runs only on the schedule and
    on demand, every test (no PR subset), and job test, Linux's, only on a PR or a push; both run the same steps."""
    path = PM_DIR / ".github/workflows/pm-go.yml"
    text = path.read_text()
    assert re.search(r'^  schedule:\n    - cron: "\d+ \d+ \* \* [0-6]"\n  workflow_dispatch:\n', text, re.M)
    js = jobs(path)
    assert set(js) == {"test", "macos"}
    assert ("    if: github.repository == 'Yeeef/pm' && (github.event_name == 'pull_request' || "
            "github.event_name == 'push')\n") in js["test"]
    assert ("    if: github.repository == 'Yeeef/pm' && (github.event_name == 'schedule' || "
            "github.event_name == 'workflow_dispatch')\n") in js["macos"]
    assert "macos-" not in js["test"] and "ubuntu-" not in js["macos"]
    assert "    steps: &steps\n" in js["test"] and js["macos"].endswith("    steps: *steps\n")
    assert "pr_run" not in text


def job_if(body: str) -> str | None:
    """A job's own `if:` expression, a folded `>-` one joined into one line; None when the job has none."""
    m = re.search(r"^    if: (.*)\n((?:      .*\n)*)", body, re.M)
    if not m:
        return None
    return " ".join(line.strip() for line in m[2].splitlines()) if m[1] == ">-" else m[1]


def test_every_job_runs_only_in_the_repo_it_is_for():
    """Yeeef/pm, private, develops pm and runs all of CI; mirror.yml pushes its main and tags to Yeeef/pm-public,
    which holds the same workflow files and must run none of them but website.yml, its Pages. So every job of every
    workflow but website.yml runs only in Yeeef/pm, and website.yml's only in Yeeef/pm-public: the guard alone, or
    first and joined with && to the job's own condition in parentheses."""
    workflows = sorted((PM_DIR / ".github/workflows").glob("*.yml"))
    assert {"mirror.yml", "website.yml"} <= {w.name for w in workflows}
    for workflow in workflows:
        repo = "Yeeef/pm-public" if workflow.name == "website.yml" else "Yeeef/pm"
        guard = f"github.repository == '{repo}'"
        for name, body in jobs(workflow).items():
            cond = job_if(body)
            assert cond is not None, (workflow.name, name)
            if cond == guard:
                continue
            rest = cond.removeprefix(f"{guard} && (")
            assert rest != cond and rest.endswith(")"), (workflow.name, name, cond)
            depth = 0  # the parenthesis opened after && closes only at the end
            for ch in rest[:-1]:
                depth += {"(": 1, ")": -1}.get(ch, 0)
                assert depth >= 0, (workflow.name, name, cond)
            assert depth == 0, (workflow.name, name, cond)


def test_every_restore_of_pm_go_s_caches_names_the_key_pm_go_saves():
    """pm-lint.yml and pm-release-build.yml restore the caches pm-go.yml saves: a key in an old form restores a stale
    cache, which its own restores keep from expiring, or none."""
    key = re.compile(r"go-[\w-]*?(?:linux-amd64|darwin-arm64|\$\{\{ matrix\.target \}\})-")
    keys = {f.name: set(key.findall(f.read_text())) for f in (PM_DIR / ".github/workflows").glob("*.yml")}
    keys = {name: ks for name, ks in keys.items() if ks}
    assert keys == {"pm-go.yml": {"go-unzipped-${{ matrix.target }}-"}, "pm-lint.yml": {"go-unzipped-linux-amd64-"},
                    "pm-release-build.yml": {"go-unzipped-${{ matrix.target }}-"}}


RELEASE_YML = PM_DIR / ".github/workflows/pm-release.yml"
spec = importlib.util.spec_from_file_location("main_ci", PM_DIR / "release" / "main_ci.py")
main_ci = importlib.util.module_from_spec(spec)
spec.loader.exec_module(main_ci)


def jobs(workflow: Path) -> dict[str, str]:
    """Each job's text, by its name: the lines under `jobs:` from one two-space-indented name to the next."""
    text = workflow.read_text().split("\njobs:\n", 1)[1]
    return dict(re.findall(r"^  ([\w-]+):\n(.*?)(?=^  [\w-]+:\n|\Z)", text, re.M | re.S))


def steps_in(job: str) -> list[str]:
    """Each step's text in a job's text, in order."""
    return re.findall(r"^      - .*?(?=^      - |\Z)", job, re.M | re.S)


def steps_by_id(job: str) -> dict[str, str]:
    """A job's steps that have an id, by it."""
    return {m[1]: s for s in steps_in(job) if (m := re.search(r"^        id: (\S+)", s, re.M))}

def step_script(workflow: Path, step_id: str) -> str:
    """The `run: |` script of the step with that id, dedented."""
    lines = workflow.read_text().splitlines()
    i = next(n for n, line in enumerate(lines) if line.strip() == f"id: {step_id}")
    i = next(n for n in range(i, len(lines)) if lines[n].strip() == "run: |") + 1
    indent = len(lines[i]) - len(lines[i].lstrip())
    script = []
    while i < len(lines) and (not lines[i].strip() or len(lines[i]) - len(lines[i].lstrip()) >= indent):
        script.append(lines[i][indent:])
        i += 1
    return "\n".join(script) + "\n"


def test_the_release_runs_on_a_push_to_main_one_run_at_a_time_and_only_its_tag_and_publish_jobs_write():
    """A push to main releases with GITHUB_TOKEN on Yeeef/pm: a tag it pushes starts no workflow, so the same run
    builds, tags and publishes; no run is cut short, so a pushed commit never lacks its tag; only the two jobs that push
    and publish may write there. The publish job then pushes the release commit and tag to Yeeef/pm-public, which no
    GITHUB_TOKEN push reaches through mirror.yml, and publishes the same release there from the same files: those two
    steps alone hold the secret PM_PUBLIC_TOKEN."""
    text = RELEASE_YML.read_text()
    assert re.search(r"^on:\n  push:\n    branches: \[main\]\n    tags: \[\"pm-v\*\"\]\n", text, re.M)
    assert re.search(r"^permissions:\n  contents: read\n", text, re.M)
    # main's pushes share one group; each hand-pushed tag has its own, so no merge replaces its pending run
    assert re.search(r"^concurrency:\n  group: pm-release-\$\{\{ github.ref \}\}\n  cancel-in-progress: false\n",
                     text, re.M)
    j = jobs(RELEASE_YML)
    assert list(j) == ["version", "build", "tag", "publish"]
    assert "needs: version\n" in j["build"] and "needs: [version, build]\n" in j["tag"]
    assert "needs: [version, build, tag]\n" in j["publish"]
    for name, body in j.items():
        writes = re.search(r"permissions:\n(?:      .*\n)*?      contents: write", body) is not None
        assert writes == (name in ("tag", "publish")), name
    assert "actions: read" in j["version"]  # main_ci.py reads the runs on the commit
    assert "release/main_ci.py \"$GITHUB_SHA\"" in j["version"] and "release/changelog.py plan" in j["version"]
    assert 'git push --atomic origin HEAD:refs/heads/main "refs/tags/pm-v$X"' in j["tag"]
    assert "github.ref_type == 'branch'" in j["tag"]
    publish = steps_by_id(j["publish"])
    assert list(publish)[-3:] == ["release", "public-push", "public-release"]  # Yeeef/pm's release first
    assert "release/publish.sh Yeeef/pm\n" in publish["release"] and "GH_TOKEN" not in publish["release"]
    assert "GH_TOKEN: ${{ github.token }}" in j["publish"]  # the job's, for Yeeef/pm
    assert '.github/scripts/push_public.sh main "refs/tags/$TAG"' in publish["public-push"]
    assert '.github/scripts/push_public.sh tag "$TAG"' in publish["public-push"]
    assert "PM_PUBLIC_TOKEN: ${{ secrets.PM_PUBLIC_TOKEN }}" in publish["public-push"]
    assert "GH_TOKEN: ${{ secrets.PM_PUBLIC_TOKEN }}" in publish["public-release"]
    assert "release/publish.sh Yeeef/pm-public" in publish["public-release"]
    assert "persist-credentials: false" in j["publish"] and "fetch-depth: 0" in j["publish"]
    secret_steps = [s for body in j.values() for s in steps_in(body) if "secrets." in s]
    assert secret_steps == [publish["public-push"], publish["public-release"]]
    assert re.findall(r"secrets\.\w+", text) == ["secrets.PM_PUBLIC_TOKEN"] * 2


def test_main_ci_waits_for_every_push_workflow_and_fails_on_any_that_did_not_pass():
    assert main_ci.push_workflows(PM_DIR) == {"pm changelog", "pm go", "pm lint", "pm tests"}  # paths: not every push
    required = {"pm go", "pm tests"}
    ok = [{"databaseId": 1, "workflowName": "pm go", "status": "completed", "conclusion": "success"},
          {"databaseId": 2, "workflowName": "pm tests", "status": "completed", "conclusion": "skipped"},
          {"databaseId": 3, "workflowName": "pm release", "status": "in_progress", "conclusion": ""}]
    assert main_ci.verdict(ok, required) == ([], [])
    assert main_ci.verdict(ok[:1], required) == ([], ["pm tests has no run yet"])
    # mirror.yml checks nothing of the commit, and a newer push's run may replace a pending one: never waited on
    mirrored = [*ok, {"databaseId": 6, "workflowName": "pm mirror", "status": "completed", "conclusion": "cancelled"}]
    assert main_ci.verdict(mirrored, required) == ([], [])
    going = [*ok, {"databaseId": 4, "workflowName": "pm release build", "status": "queued", "conclusion": ""}]
    assert main_ci.verdict(going, required) == ([], ["pm release build is queued"])
    failed, _ = main_ci.verdict([*ok, {"databaseId": 5, "workflowName": "pm lint", "status": "completed",
                                       "conclusion": "cancelled", "url": "u"}], required)
    assert failed == ["pm lint concluded cancelled (u)"]


class Origin:
    """A clone of pm's release files on a local bare origin, at a release tag, with a fake gh: `gh release view` passes
    unless the tag is in $UNPUBLISHED (Yeeef/pm, the repo's own) or, with --repo Yeeef/pm-public, in
    $UNPUBLISHED_PUBLIC, and `gh run list` prints $FAKE_RUNS."""

    def __init__(self, tmp: Path):
        self.tmp, self.dir = tmp, tmp / "clone"
        bin_dir = tmp / "bin"
        bin_dir.mkdir()
        (bin_dir / "gh").write_text("""#!/bin/sh
case "$1 $2" in
  "release view")
    case "$4 ${5:-}" in
      "--repo Yeeef/pm-public") unpublished=$UNPUBLISHED_PUBLIC ;;
      --repo*) echo "fake gh: $*" >&2; exit 2 ;;
      *) unpublished=$UNPUBLISHED ;;
    esac
    case " $unpublished " in *" $3 "*) echo "release not found" >&2; exit 1 ;; esac ;;
  "run list") cat "$FAKE_RUNS" ;;
  *) echo "fake gh: $*" >&2; exit 2 ;;
esac
""")
        (bin_dir / "gh").chmod(0o755)
        self.runs = tmp / "runs.json"
        self.env = {**os.environ, "PATH": f"{bin_dir}:{os.environ['PATH']}", "FAKE_RUNS": str(self.runs),
                    "UNPUBLISHED": "", "UNPUBLISHED_PUBLIC": "", "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t",
                    "GIT_COMMITTER_EMAIL": "t@t"}
        self.dir.mkdir()
        for path in ("CHANGELOG.md", "changelog.d/README.md", "install.sh", "release/changelog.py",
                     "release/main_ci.py"):
            (self.dir / path).parent.mkdir(exist_ok=True)
            shutil.copy(PM_DIR / path, self.dir / path)
        shutil.copytree(PM_DIR / ".github", self.dir / ".github")
        self.git("init", "-q", "-b", "main")
        self.commit("base")
        newest = re.search(r"^## \[(\S+)\]", (self.dir / "CHANGELOG.md").read_text(), re.M)[1]
        self.last = newest
        self.git("tag", f"pm-v{newest}")
        subprocess.run(["git", "init", "-q", "--bare", "-b", "main", str(tmp / "origin.git")], check=True)
        self.git("remote", "add", "origin", str(tmp / "origin.git"))
        self.git("push", "-q", "origin", "main", "--tags")
        self.passed()

    def git(self, *args: str) -> str:
        return subprocess.run(["git", *args], cwd=self.dir, env=self.env, check=True, capture_output=True,
                              text=True).stdout.strip()

    def commit(self, message: str):
        self.git("add", "-A")
        self.git("commit", "-q", "--allow-empty", "-m", message)

    def merge(self, files: dict[str, str]) -> str:
        """A PR merged: files written, committed and pushed to main."""
        for name, body in files.items():
            (self.dir / name).parent.mkdir(exist_ok=True)
            (self.dir / name).write_text(body)
        self.commit("a merge")
        self.git("push", "-q", "origin", "HEAD:main")
        return self.git("rev-parse", "HEAD")

    def passed(self, conclusion: str = "success"):
        self.runs.write_text(json.dumps([{"databaseId": i, "workflowName": w, "status": "completed",
                                          "conclusion": conclusion, "url": "u"}
                                         for i, w in enumerate(sorted(main_ci.push_workflows(PM_DIR)))]))

    def step(self, step_id: str, sha: str, **extra: str) -> tuple[subprocess.CompletedProcess, dict[str, str]]:
        """Run the release workflow's step as GitHub runs it on a push of sha: bash -e, its outputs read back."""
        out = self.tmp / "output"
        out.write_text("")
        env = {k: v for k, v in self.env.items() if not k.startswith(("GIT_AUTHOR_", "GIT_COMMITTER_"))}  # as a runner
        r = subprocess.run(["bash", "-e", "-c", step_script(RELEASE_YML, step_id)], cwd=self.dir, capture_output=True,
                           text=True, check=False, env={**env, "GITHUB_SHA": sha, "GITHUB_OUTPUT": str(out),
                                                        "GITHUB_STEP_SUMMARY": str(self.tmp / "summary"), **extra})
        return r, dict(line.split("=", 1) for line in out.read_text().splitlines())


ADDED = {"changelog.d/a.md": "Adds A.\n\n### Added\n\n- A.\n"}


@pytest.mark.integration  # a bare origin
def test_a_push_to_main_releases_only_what_the_plan_says_once_main_s_ci_passed(tmp_path):
    o = Origin(tmp_path)
    major, minor, patch = (int(p) for p in o.last.split("."))
    sha = o.merge({"README": "docs only"})
    r, out = o.step("plan", sha)
    assert r.returncode == 0 and out == {"release": "false"}, r.stderr
    sha = o.merge({**ADDED, "release/hold": "Feature F, completed by #9\n"})
    r, out = o.step("plan", sha)
    assert r.returncode == 0 and out == {"release": "false"}, r.stderr
    assert "release/hold holds releases: Feature F" in (tmp_path / "summary").read_text()
    o.git("rm", "-q", "release/hold")
    o.commit("the feature is complete")
    o.git("push", "-q", "origin", "main")
    sha = o.git("rev-parse", "HEAD")
    r, out = o.step("plan", sha)
    x = f"{major}.{minor}.{patch + 1}"  # an Added entry with no upgrade step: a patch
    assert r.returncode == 0 and out == {"release": "true", "version": x, "prerelease": "false", "tag": f"pm-v{x}"}, (
        r.stderr)

    o.passed("failure")  # main's CI on the commit failed: no release, and the run fails
    r, out = o.step("plan", sha)
    assert r.returncode == 1 and "did not pass, so it does not release" in r.stderr and "release" not in out
    o.passed()
    r, _ = o.step("plan", sha, UNPUBLISHED=f"pm-v{o.last}")  # a tag whose publish failed comes first
    assert r.returncode == 1 and f"tag pm-v{o.last} has no GitHub release" in r.stdout
    r, out = o.step("plan", o.git("rev-parse", "HEAD^"))  # main moved past the pushed commit
    assert r.returncode == 0 and out == {"release": "false"}

    # from 0.16.6 on, the last release must be on Yeeef/pm-public too; before it, on Yeeef/pm alone
    if [int(p) for p in o.last.split(".")] < [0, 16, 6]:
        _, out = o.step("plan", sha, UNPUBLISHED_PUBLIC=f"pm-v{o.last}")
        assert out.get("release") == "true"
    o.git("tag", "pm-v99.0.0")
    r, _ = o.step("plan", sha, UNPUBLISHED_PUBLIC="pm-v99.0.0")
    assert r.returncode == 1 and "tag pm-v99.0.0 has no GitHub release on Yeeef/pm-public" in r.stdout, r.stderr
    assert "gh run rerun <run id> --failed" in r.stdout


@pytest.mark.integration  # a bare origin
def test_the_tag_step_pushes_the_release_commit_and_tag_together_or_neither_when_main_moved(tmp_path):
    o = Origin(tmp_path)
    sha = o.merge(ADDED)
    x = "9.9.9"  # the version the plan gave; any version newer than the changelog's
    r, out = o.step("push", sha, X=x)
    assert r.returncode == 0 and out == {"pushed": "true"}, r.stderr
    o.git("fetch", "-q", "origin", "--tags")
    released = o.git("rev-parse", "origin/main")
    assert o.git("rev-parse", f"pm-v{x}^{{commit}}") == released and o.git("rev-parse", "origin/main^") == sha
    assert o.git("diff", "--name-status", sha, released).splitlines() == ["M\tCHANGELOG.md", "D\tchangelog.d/a.md"]
    assert o.git("ls-tree", "--name-only", released, "changelog.d/") == "changelog.d/README.md"  # pm embeds the dir
    assert o.git("log", "-1", "--format=%an <%ae>%n%s", released) == (
        "github-actions[bot] <41898282+github-actions[bot]@users.noreply.github.com>\nRelease pm 9.9.9")
    assert f"## [{x}] - " in o.git("show", f"{released}:CHANGELOG.md")

    o.git("reset", "-q", "--hard", released)
    sha = o.merge({"changelog.d/b.md": "Fixes B.\n\n### Fixed\n\n- B.\n"})
    o.git("checkout", "-q", "-b", "other")
    o.merge({"README": "a later merge"})  # main moves on while the run builds
    o.git("checkout", "-q", "--detach", sha)
    r, out = o.step("push", sha, X="9.9.10")
    assert r.returncode == 0 and out == {"pushed": "false"}, r.stderr
    assert not o.git("ls-remote", "origin", "refs/tags/pm-v9.9.10")
    assert "main moved past" in (tmp_path / "summary").read_text()



MIRROR_YML = PM_DIR / ".github/workflows/mirror.yml"
PUSH_PUBLIC = PM_DIR / ".github/scripts/push_public.sh"
PUBLIC_URL = "https://x-access-token:tok@github.com/Yeeef/pm-public"


def test_the_mirror_pushes_each_push_to_main_and_each_tag_to_pm_public_with_its_token():
    """mirror.yml: on every push to main and pm-v* tag, one run per ref at a time, none cut short; a full clone of main
    whose git keeps no GITHUB_TOKEN header (it would replace the token in pm-public's URL); push_public.sh with the PAT,
    the tag for a tag, the pushed commit otherwise; main_ci.py never waits for it."""
    text = MIRROR_YML.read_text()
    assert re.search(r"^name: pm mirror\n", text, re.M)
    assert re.search(r"^on:\n  push:\n    branches: \[main\]\n    tags: \[\"pm-v\*\"\]\n\n", text, re.M)
    assert re.search(r"^permissions:\n  contents: read\n", text, re.M)
    assert re.search(r"^concurrency:\n  group: pm-mirror-\$\{\{ github.ref \}\}\n  cancel-in-progress: false\n",
                     text, re.M)
    (body,) = jobs(MIRROR_YML).values()
    for line in ("ref: main", "fetch-depth: 0", "persist-credentials: false",
                 "PM_PUBLIC_TOKEN: ${{ secrets.PM_PUBLIC_TOKEN }}",
                 '.github/scripts/push_public.sh tag "$GITHUB_REF_NAME"',
                 '.github/scripts/push_public.sh main "$GITHUB_SHA"'):
        assert line in body, line
    assert "pm mirror" not in main_ci.push_workflows(PM_DIR)


class Public:
    """A clone with a bare origin standing in for Yeeef/pm-public: git sends pm-public's token URL to it."""

    def __init__(self, tmp: Path):
        self.bare, self.dir = tmp / "public.git", tmp / "clone"
        subprocess.run(["git", "init", "-q", "--bare", "-b", "main", str(self.bare)], check=True)
        self.env = {**os.environ, "PM_PUBLIC_TOKEN": "tok", "GIT_CONFIG_COUNT": "1",
                    "GIT_CONFIG_KEY_0": f"url.{self.bare}.insteadOf", "GIT_CONFIG_VALUE_0": PUBLIC_URL,
                    "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t",
                    "GIT_COMMITTER_EMAIL": "t@t"}
        self.dir.mkdir()
        self.git("init", "-q", "-b", "main")

    def git(self, *args: str, cwd: Path | None = None) -> str:
        return subprocess.run(["git", *args], cwd=cwd or self.dir, env=self.env, check=True, capture_output=True,
                              text=True).stdout.strip()

    def commit(self, message: str) -> str:
        self.git("commit", "-q", "--allow-empty", "-m", message)
        return self.git("rev-parse", "HEAD")

    def push(self, *args: str, **env: str) -> subprocess.CompletedProcess:
        return subprocess.run([str(PUSH_PUBLIC), *args], cwd=self.dir, env={**self.env, **env}, capture_output=True,
                              text=True, check=False)

    def ref(self, name: str) -> str:
        return self.git("rev-parse", name, cwd=self.bare)


@pytest.mark.integration  # a bare origin
def test_push_public_pushes_main_and_tags_never_forced_and_judges_by_what_pm_public_holds(tmp_path):
    p = Public(tmp_path)
    first = p.commit("first")
    second = p.commit("second")
    assert p.push("main", second).returncode == 0 and p.ref("main") == second
    r = p.push("main", first)  # an older run: rejected as non-fast-forward, and pm-public's main holds it
    assert r.returncode == 0 and p.ref("main") == second, r.stderr
    assert p.push("main", second).returncode == 0  # a re-run

    p.git("checkout", "-q", "--orphan", "other")
    stray = p.commit("not on main")
    r = p.push("main", stray)  # pm-public's main does not contain it, and no force makes it
    assert r.returncode == 1 and "does not contain" in r.stdout and p.ref("main") == second

    p.git("tag", "pm-v9.9.9", first)
    assert p.push("tag", "pm-v9.9.9").returncode == 0 and p.ref("pm-v9.9.9") == first
    assert p.push("tag", "pm-v9.9.9").returncode == 0  # a re-run
    p.git("tag", "-a", "-m", "annotated", "pm-v9.9.10", second)
    assert p.push("tag", "pm-v9.9.10").returncode == 0
    assert p.ref("refs/tags/pm-v9.9.10") == p.git("rev-parse", "refs/tags/pm-v9.9.10")  # the tag object itself
    p.git("tag", "-f", "pm-v9.9.9", second)  # a moved tag fails hard and moves nothing
    r = p.push("tag", "pm-v9.9.9")
    assert r.returncode == 1 and "a release tag never moves" in r.stdout and p.ref("pm-v9.9.9") == first

    r = p.push("main", second, PM_PUBLIC_TOKEN="")
    assert r.returncode == 1 and "secret PM_PUBLIC_TOKEN is not set" in r.stdout
    for pasted in (" tok", "tok\n", "\ntok"):  # a token pasted with a space or line break makes git refuse the URL
        r = p.push("main", second, PM_PUBLIC_TOKEN=pasted)
        assert r.returncode == 1 and "holds a space or line break" in r.stdout, pasted


def test_publish_creates_a_release_once_and_a_rerun_keeps_it_only_with_the_same_assets(tmp_path):
    """release/publish.sh, as the publish job runs it for each repo: gh (a fake keeping releases under $GH_STATE, by
    --repo) creates the release with the four assets and the notes; a re-run finds it and passes only when its assets
    are these, byte for byte."""
    bin_dir, state, work = tmp_path / "bin", tmp_path / "state", tmp_path / "work"
    bin_dir.mkdir(), state.mkdir(), (work / "dist").mkdir(parents=True)
    (bin_dir / "gh").write_text(r"""#!/bin/sh
set -eu
[ "$1" = release ] || { echo "fake gh: $*" >&2; exit 2; }
cmd=$2 tag=$3
shift 3
[ "$1" = --repo ] || { echo "fake gh: no --repo: $*" >&2; exit 2; }
dir="$GH_STATE/$2/$tag"
shift 2
case $cmd in
  view)
    [ -z "${GH_FAIL:-}" ] || { echo "HTTP 401: Bad credentials" >&2; exit 1; }
    [ -d "$dir" ] || { echo "release not found" >&2; exit 1; } ;;
  download) [ "$1" = --dir ] && cp "$dir"/assets/* "$2"/ ;;
  create)
    mkdir -p "$dir/assets"
    echo "$*" > "$dir/args"
    for a; do case $a in dist/*) cp "$a" "$dir/assets/" ;; esac; done ;;
  *) echo "fake gh: $cmd" >&2; exit 2 ;;
esac
""")
    (bin_dir / "gh").chmod(0o755)
    x = "9.9.9"
    assets = [f"pm-{x}-darwin-arm64.tar.gz", f"pm-{x}-linux-amd64.tar.gz", "SHA256SUMS", "install.sh"]
    for a in assets:
        (work / "dist" / a).write_text(a)
    (work / "notes.md").write_text("notes\n")
    env = {**os.environ, "PATH": f"{bin_dir}:{os.environ['PATH']}", "GH_STATE": str(state), "X": x,
           "TAG": f"pm-v{x}", "PRERELEASE": "false"}

    def publish(repo: str) -> subprocess.CompletedProcess:
        return subprocess.run([str(PM_DIR / "release/publish.sh"), repo], cwd=work, env=env, capture_output=True,
                              text=True, check=False)

    for repo in ("Yeeef/pm", "Yeeef/pm-public"):
        r = publish(repo)
        assert r.returncode == 0 and f"published release pm-v{x} on {repo}" in r.stdout, r.stderr
        release = state / repo / f"pm-v{x}"
        assert sorted(p.name for p in (release / "assets").iterdir()) == sorted(assets)
        assert (release / "args").read_text() == (
            f"--verify-tag --title pm {x} --notes-file notes.md " + " ".join(f"dist/{a}" for a in assets) + "\n")
    r = publish("Yeeef/pm-public")  # gh run rerun --failed: the same files
    assert r.returncode == 0 and "already has release" in r.stdout, r.stderr
    (work / "dist/SHA256SUMS").write_text("rebuilt")
    r = publish("Yeeef/pm-public")
    assert r.returncode == 1 and "asset SHA256SUMS that differs" in r.stdout
    (work / "dist/SHA256SUMS").write_text("SHA256SUMS")
    (state / "Yeeef/pm-public" / f"pm-v{x}" / "assets/install.sh").unlink()
    r = publish("Yeeef/pm-public")
    assert r.returncode == 1 and "a release's assets never change" in r.stdout
    env["GH_FAIL"] = "1"  # a view that fails for another reason creates nothing
    r = publish("Yeeef/pm-public")
    assert r.returncode == 1 and "cannot read Yeeef/pm-public's release" in r.stdout and "Bad credentials" in r.stderr
    del env["GH_FAIL"]
    env["PRERELEASE"], env["TAG"] = "true", f"pm-v{x}-rc.1"
    assert publish("Yeeef/pm").returncode == 0
    assert (state / f"Yeeef/pm/pm-v{x}-rc.1/args").read_text().startswith("--verify-tag --prerelease --title")
