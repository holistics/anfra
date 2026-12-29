# Experimental ops

An experimental op is a core command that may change, or go, in a minor release, such as `experimental.observability.task.start`. This plan is to give every experimental op one life cycle: how the op starts, changes, and becomes stable or is removed.

The rules belong in [commands and API](../designs/commands-and-api.md), beside [deprecation before removal](../designs/commands-and-api.md#deprecation-before-removal), which covers stable commands.

## Start

- [ ] **Decide** what marks an op as experimental: the `experimental.` in its name alone, or its definition too.
- [ ] Say that the op may change in a minor release in the CLI's help, the MCP tool's description, and the OpenAPI document.

## Change

The contract check (`scripts/openapi.sh`) treats an experimental op as a stable one, so a breaking change to it fails CI unless a commit declares it (`feat!:`).

- [ ] **Decide** whether a breaking change to an experimental op must be declared, or only noted in the changelog. Make the contract check follow.
- [ ] **Decide** whether an experimental op can change without a deprecation period.

## Become stable

- [ ] **Decide** what an op must meet to become stable, and who decides that it does.
- [ ] Keep the experimental name working beside the stable one for a release, in the CLI, over HTTP, and over MCP.

## Be removed

- [ ] **Decide** how much notice users get before an experimental op is removed.
- [ ] **Decide** what a call to a removed op answers.
