"""Publish a new release. An unfinished publication requires manual recovery."""

import json
import os

from plan import output, require, run, stable, target


def verify_tag(version, sha):
    actual = run("gh", "api", "repos/{owner}/{repo}/commits/refs/tags/" + version, "--jq", ".sha")
    require(actual == sha, "Tag target changed")


def verify_draft(version, sha, notes):
    draft = json.loads(run("gh", "release", "view", version, "--json", "isDraft,targetCommitish,body,assets"))
    require(draft["isDraft"] and draft["targetCommitish"] == sha and
            draft["body"].replace("\r\n", "\n").startswith(notes) and
            not draft["assets"],
            "Draft or uploaded assets differ from the verified build")


def publish(mode, tag, sha, version, previous):
    require(mode != "check" and version, "Invalid release request")
    require(target(mode, tag, sha) == (previous, version), "Release history changed during build")
    if mode == "weekly":
        main = run("gh", "api", "repos/{owner}/{repo}/git/ref/heads/main", "--jq", ".object.sha")
        if main != sha:
            return output(decision="skipped", reason="main advanced during the build", url="")

    notes = "Source commit: " + sha
    if mode != "tag":
        run("gh", "api", "repos/{owner}/{repo}/git/refs", "-f", "ref=refs/tags/" + version, "-f", "sha=" + sha)
    verify_tag(version, sha)

    newest = bool(stable(version) and (not previous or stable(version) > stable(previous)))
    flags = ["--notes-start-tag", previous] if previous and newest else []
    if not stable(version):
        flags.append("--prerelease")
    run("gh", "release", "create", version, "--draft", "--verify-tag", "--target", sha,
        "--title", version, "--generate-notes", "--notes", notes, *flags)

    verify_draft(version, sha, notes)
    verify_tag(version, sha)
    run("gh", "release", "edit", version, "--draft=false", "--latest=" + str(newest).lower())
    release = json.loads(run("gh", "release", "view", version, "--json", "isDraft,isPrerelease,url"))
    require(not release["isDraft"] and release["isPrerelease"] == (not stable(version)), "Publication failed")
    output(decision="published", reason="Published verified release", url=release["url"])


if __name__ == "__main__":
    publish(*(os.environ[key] for key in ("MODE", "TAG", "GITHUB_SHA", "VERSION", "PREVIOUS")))
