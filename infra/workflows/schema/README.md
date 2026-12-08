# Open Workflow Specification schema (vendored)

`workflow-1.0.3.json` is the **Open Workflow Specification 1.0.3** JSON Schema
that the Scaleway Data Orchestrator workflow DSL is based on. `make dsl-validate`
checks every `infra/workflows/*.yaml` against it.

## Provenance

- Source: <https://open-workflow-specification.org/schemas/1.0.3/workflow.json>
  (this is also the `$id` claimed by Scaleway's own published schema, see
  <https://www.scaleway.com/en/docs/data-orchestrator/reference-content/workflow-schema/>)
- `$id`: `https://open-workflow-specification.org/schemas/1.0.3/workflow.yaml`
- `$schema`: `https://json-schema.org/draft/2020-12/schema`
- Vendored so `plan`/`apply` validate offline, without network access.

## Why not Scaleway's published schema?

Scaleway publishes a "Workflow schema" YAML for editor autocompletion, but it
is **out of sync with the Data Orchestrator API** and is not used here:

- It predates the `call: serverless_function` / `call: serverless_job` /
  `call: serverless_container` action tasks documented in
  [Action tasks](https://www.scaleway.com/en/docs/data-orchestrator/reference-content/action-tasks/)
  and **rejects** them as unexpected properties.
- It is not strictly valid YAML (several `description` scalars contain an
  unquoted `: `), so compliant parsers refuse to load it.

The Data Orchestrator API validator is derived from the Open Workflow
Specification, so vendoring the official schema catches the same structural
failures (e.g. a `do` item whose value is an array instead of a task object,
which produced `cannot unmarshal array into Go value of type map[string]interface {}`).
Because the spec's `call` value is free-form, the validator also checks every
action task's `call` against the four values the Data Orchestrator documents
(`serverless_job`, `serverless_function`, `serverless_container`, `http`).
Semantics that only the API knows (function UUIDs, regions, etc.) are still
validated at `apply` time.

## Regenerating / upgrading

```bash
curl -sSL -o workflow-1.0.3.json \
  https://open-workflow-specification.org/schemas/1.0.3/workflow.json
```

Rename the file to match the new DSL version (`workflow-<dsl-version>.json`)
and update `dsl-validate` in `infra/scripts/dsl-validate.py` and the `document.dsl`
values in `infra/workflows/*.yaml` accordingly.
