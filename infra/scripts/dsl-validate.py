#!/usr/bin/env python3
"""Validate the Scaleway Data Orchestrator workflow DSL.

Checks every YAML under ``infra/workflows/`` against the Open Workflow
Specification 1.0.3 JSON Schema vendored at
``infra/workflows/schema/workflow-1.0.3.json``, and verifies that each action
task's ``call`` is one of the values the Data Orchestrator documents.

Run it via ``make dsl-validate`` (or ``make validate/plan/apply``, which depend
on it). Requires python3 with PyYAML and jsonschema.

Exit codes:
  0  all workflow files are valid
  1  at least one workflow file is invalid
  2  missing dependency or schema / workflow files
"""

import json
import os
import sys

try:
    import yaml
    from jsonschema import Draft202012Validator
except ImportError as exc:  # pragma: no cover - exercised only on broken setups
    print(f"error: missing dependency: {exc.name}", file=sys.stderr)
    print("install it with: python3 -m pip install pyyaml jsonschema", file=sys.stderr)
    sys.exit(2)

HERE = os.path.dirname(os.path.abspath(__file__))
WORKFLOWS_DIR = os.path.normpath(os.path.join(HERE, "..", "workflows"))
SCHEMA_PATH = os.path.normpath(
    os.path.join(WORKFLOWS_DIR, "schema", "workflow-1.0.3.json")
)

# Action task `call` values documented by Scaleway for the Data Orchestrator:
# https://www.scaleway.com/en/docs/data-orchestrator/reference-content/action-tasks/
CALL_TYPES = {"serverless_job", "serverless_function", "serverless_container", "http"}
# `call: serverless_function` requires an id and a region in `with` (docs).
FUNCTION_CALL_WITH_REQUIRED = ("id", "region")


def load_schema():
    try:
        with open(SCHEMA_PATH, encoding="utf-8") as fh:
            schema = json.load(fh)
    except FileNotFoundError:
        print(f"error: schema not found: {SCHEMA_PATH}", file=sys.stderr)
        sys.exit(2)
    try:
        Draft202012Validator.check_schema(schema)
    except Exception as exc:
        print(f"error: invalid schema {SCHEMA_PATH}: {exc}", file=sys.stderr)
        sys.exit(2)
    return schema


def find_call_tasks(node):
    """Yield every task dict containing a ``call`` key, at any depth."""
    if isinstance(node, dict):
        if "call" in node:
            yield node
        for value in node.values():
            yield from find_call_tasks(value)
    elif isinstance(node, list):
        for item in node:
            yield from find_call_tasks(item)


def validate_document(schema, dsl):
    """Return a list of (path, message) errors for one workflow document."""
    errors = []

    validator = Draft202012Validator(schema)
    for err in validator.iter_errors(dsl):
        path = "/".join(str(part) for part in err.path) or "(root)"
        errors.append((path, err.message))

    # The spec's `call` value is free-form (see schema/README.md), so check it
    # against the action tasks Data Orchestrator actually implements.
    for task in find_call_tasks(dsl):
        call = task.get("call")
        if not isinstance(call, str):
            errors.append(("call", f"`call` must be a string, got {type(call).__name__}"))
            continue
        if call not in CALL_TYPES:
            errors.append(("call", f"unknown call type {call!r}; expected one of "
                                   f"{sorted(CALL_TYPES)}"))
        if call == "serverless_function":
            with_args = task.get("with", {})
            if not isinstance(with_args, dict) or not all(
                key in with_args for key in FUNCTION_CALL_WITH_REQUIRED
            ):
                errors.append(
                    ("with",
                     f"serverless_function call must set 'with' with "
                     f"{', '.join(FUNCTION_CALL_WITH_REQUIRED)}")
                )
    return errors


def main():
    schema = load_schema()
    files = sorted(
        path for path in os.listdir(WORKFLOWS_DIR)
        if path.endswith(".yaml") or path.endswith(".yml")
    )
    if not files:
        print(f"error: no workflow files found in {WORKFLOWS_DIR}", file=sys.stderr)
        sys.exit(2)

    print(f"Validating {len(files)} workflow file(s) against the Open Workflow "
          f"Specification 1.0.3 schema ({SCHEMA_PATH})")

    failed = 0
    for name in files:
        path = os.path.join(WORKFLOWS_DIR, name)
        try:
            with open(path, encoding="utf-8") as fh:
                dsl = yaml.safe_load(fh)
        except yaml.YAMLError as exc:
            print(f"- {name}: INVALID (could not parse YAML)")
            print(f"    {exc}")
            failed += 1
            continue

        errors = validate_document(schema, dsl)
        if errors:
            failed += 1
            print(f"- {name}: INVALID")
            for path, message in errors:
                print(f"    {path}: {message}")
        else:
            print(f"- {name}: OK")

    if failed:
        print(f"\n{failed} workflow file(s) failed validation")
        sys.exit(1)
    print("\nAll workflow definitions are valid.")


if __name__ == "__main__":
    main()
