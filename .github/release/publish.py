"""Recheck release state after the read-only build. Never replace an existing asset."""

import os

from plan import ancestor, api, bump, commit, history, output, require, stable, valid_tag


def verify_tag(version, sha):
    obj = api("git/ref/tags/" + version)["object"]
    while obj["type"] == "tag":
        obj = api("git/tags/" + obj["sha"])["object"]
    require(obj["type"] == "commit" and obj["sha"] == sha, "Tag target changed")


def draft_for(version, sha, previous, notes):
    data = dict(tag_name=version, target_commitish=sha)
    if previous and stable(version) and stable(version) > stable(previous):
        data["previous_tag_name"] = previous
    body = api("releases/generate-notes", "POST", **data)["body"]
    return api("releases", "POST", tag_name=version, target_commitish=sha, name=version,
               draft=True, prerelease=not stable(version), body=body + "\n\n" + notes)


def publish(mode, tag, sha, version, previous):
    require(valid_tag(version) and commit("HEAD") == sha and ancestor(sha, "origin/main"),
            "Invalid release target")
    require((mode == "tag" and version == tag) or
            (mode in ("weekly", "major", "minor", "patch") and previous and
             version == bump(previous, mode) and ancestor("refs/tags/" + previous, sha)),
            "Invalid release request")
    releases, latest, pending, tags = history()
    release = releases.get(version)
    if version in tags:
        verify_tag(version, sha)
    else:
        require(mode != "tag" and not release, "Expected tag is missing")
    if release and not release["draft"]:
        return output(decision="skipped", reason="Version already published", url="")
    require(latest == previous and not pending - {version}, "Release history changed during build")
    if mode == "weekly" and api("git/ref/heads/main")["object"]["sha"] != sha:
        return output(decision="skipped", reason="main advanced during the build", url="")

    notes = "Source commit: " + sha
    if version not in tags:
        api("git/refs", "POST", ref="refs/tags/" + version, sha=sha)
        verify_tag(version, sha)

    if release:
        require(release["target_commitish"] == sha and release["body"].endswith(notes) and not release["assets"],
                "Draft does not match the verified build")
    else:
        release = draft_for(version, sha, previous, notes)
    path = "releases/" + str(release["id"])
    current = api(path)
    require(current["draft"] and current["tag_name"] == version and
            current["body"].endswith(notes) and not current["assets"],
            "Draft changed or contains unexpected assets")
    verify_tag(version, sha)
    make_latest = stable(version) and (not previous or stable(version) > stable(previous))
    published = api(path, "PATCH", draft=False, prerelease=not stable(version),
                    make_latest="true" if make_latest else "false")
    require(not published["draft"] and published["tag_name"] == version, "Publication failed")
    output(decision="published", reason="Published verified release", url=published["html_url"])


if __name__ == "__main__":
    publish(*(os.environ[key] for key in ("MODE", "TAG", "SHA", "VERSION", "PREVIOUS")))
