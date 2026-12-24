# CI and releases for flexi

Pull requests and pushes to main run the test suite. A separate Release workflow decides whether to publish a Go module version. This repository has no release schedule of its own.

## Entry point for other repositories

An external scheduler with Actions write access can send a workflow_dispatch event to [release.yml](../../.github/workflows/release.yml) on main. It supplies the mode and tracks the resulting run in this repository. The run uses the commit selected at dispatch.

| Mode | What the caller can expect |
| --- | --- |
| check | Evaluate the weekly rules and report a possible patch version. No publication job runs. |
| weekly | Run the same evaluation. On a candidate, test the commit and publish the next patch if main still points to it. |

After a successful run, download the artifact named release-result-1 for the first attempt. For a rerun, use the new attempt number. The workflow keeps the artifact for 14 days. It contains result.json with mode, sha, previous, version, decision, reason and url. A candidate is a preview. Only published confirms a new release. A manual decision requires review, and skipped means no new publication.

## Workflows inside this repository

Release plans the version in its first job and uses workflow_call for publication and tests. The external caller only needs the run ID for Release.

| Workflow | Trigger or caller | Responsibility |
| --- | --- | --- |
| [Test](../../.github/workflows/test.yaml) | Pull requests, pushes to main and calls from Release publish | Run the release script tests and the Go suite under the required check Tests |
| [Release](../../.github/workflows/release.yml) | Dispatch on main or push of a new version tag | Read tags, GitHub Releases and merged PRs, then return the previous version, decision, reason and proposed version |
| [Release publish](../../.github/workflows/release-publish.yml) | Release via workflow_call for a candidate outside check mode | Call Test, recheck the tag and release history, create the tag when needed and publish a GitHub Release |

Test runs Go from [go.mod](../../go.mod) and requires at least one passing Go test in the log. A [Renovate](../../renovate.json) PR goes through the same check as any other PR. Merging it runs Test on main.

The [planner](../../.github/release/plan.py) compares the entire change since the highest stable GitHub Release. The [module comparison](../../.github/release/impact.py) uses the declared requirements and Go toolchain in go.mod. Compatible updates to indirect and test dependencies also qualify. A change to the module set, a source change or an incompatible version requires review. A change to go.sum alone with the same requirements and toolchain does not warrant a release.

## Maintainer actions

To preview the current main branch, run the following from the repository root.

```bash
gh workflow run release.yml --ref main -f mode=check
```

A human maintainer can select patch, minor or major in Actions → Release on main after reviewing the diff. Bot requests for these modes are rejected. For a first release or a specific version, push a new version tag such as v1.0.0 on a tested commit in the history of main. A tag push runs Release in tag mode.

The tag identifies the Go module version. Test the commit before pushing a tag because consumers can resolve the module as soon as the tag is available. The [publication step](../../.github/release/publish.py) uses this repository's contents write permission. It publishes release notes and the source commit without attaching binary archives. If publication stops after creating a tag or draft, check the original commit and complete the release manually. Never move a published module tag.
