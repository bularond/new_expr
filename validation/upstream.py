"""Run the language and execution tests shipped with the pinned Expr module.

The temporary copy only redirects imports. Test bodies and test data are left
unchanged. It doesn't modify the module cache or the working tree.
"""

import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
ORIGINAL = "github.com/expr-lang/expr"
MODULE = "github.com/bularond/new_expr"


def prepare(target):
    env = dict(os.environ, GOWORK="off")
    source = Path(subprocess.check_output(
        ["go", "list", "-m", "-f", "{{.Dir}}", ORIGINAL], cwd=ROOT, env=env, text=True
    ).strip())
    if not (source / "expr_test.go").is_file():
        raise SystemExit("Run go mod download in new_expr before importing the upstream tests")
    for name in ("go.mod", "go.sum", "expr.go"):
        shutil.copyfile(ROOT / name, target / name)
    for pkg in ("vm", "ast", "file", "parser", "compiler", "docgen"):
        shutil.copytree(ROOT / pkg, target / pkg, ignore=shutil.ignore_patterns("*_test.go"))
    shutil.copytree(source / "testdata", target / "testdata")
    for path in [source / "expr_test.go", source / "vm" / "vm_test.go",
                 source / "vm" / "program_test.go", *(source / "test").rglob("*")]:
        if not path.is_file():
            continue
        dest = target / path.relative_to(source)
        dest.parent.mkdir(parents=True, exist_ok=True)
        if path.suffix != ".go":
            shutil.copyfile(path, dest)
            continue
        data = re.sub(r'"github.com/expr-lang/expr(?="|/(?:test|ast|vm|file|parser|compiler|docgen)\b)',
                      '"' + MODULE, path.read_text())
        dest.write_text(data)
    shutil.copyfile(ROOT / "validation/testdata/parity_test.go",
                    target / "test/fuzz/parity_test.go")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="new-expr-upstream-") as tmp:
        prepare(Path(tmp))
        # A legacy ExampleOperator_Decimal name fails vet in recent Go.
        # Run go vet separately over new_expr, excluding these external fixtures.
        cmd = ["go", "test", "-vet=off", *sys.argv[1:], ".", "./vm", "./test/..."]
        sys.exit(subprocess.call(cmd, cwd=tmp, env=dict(os.environ, GOWORK="off")))
