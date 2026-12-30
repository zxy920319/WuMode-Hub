# Delivery before or after planning

Start with the intended outcome. A project can receive a merged change directly from GitHub without a spec, brainstorming session or ticket. Open Change log on the board, bind the verified provider and import the PR. A manual address alone grants no provider access. The sync timestamp is for successful reconciliation, independent of manual import and deployment.

To continue from existing work, expand the delivered PR and choose Draft spec from delivery. This prepares an unsaved draft with links to the PR and original change. Review the source, write the remaining requirements, then publish only if wanted. Use existing task creation to link the spec. Record a separate contribution for each ticket and criterion using the original delivery. A contribution does not close the ticket. Follow any steps explicitly required by the owner.

For new checkouts the setup preview and apply commands use this approach in PROJECT.md. Existing project files remain unchanged. No historical import is required.

## Verify the local entry

Use a Client build that reports `diff.baseline`. In this repository, run the following read-only check before considering any synchronization.

```sh
wumode setup --project-id 04c5f01d-3d8f-451e-9cb6-70770a243ab6 --plan
```

With the known Hub block and matching Git origin, the current configuration resolves to one UUID even if retired files remain. Expect `file=AGENTS.md`, `changed=false`, `requires_pr=false` and `diff.action=preserve`. Keep the project-specific section and the local [build](../README.md) and [contribution](../CONTRIBUTING.md) instructions. Normal shared publications change the authorized overview or task context without creating repository edits. Offline checks cannot authorize restricted actions.

In a temporary checkout, preview an unbound neutral hint with `wumode setup --plan`. Review the generated content before applying the returned plan. A second preview should be unchanged. An edit between preview and apply invalidates the plan. Editing inside either marker family or mixing the two should stop setup with a diagnostic. Check the original locally, avoid pasting private text into a PR and rerun the preview after manual resolution. Explicit scaffolding uses generic placeholders and preserves existing files.
