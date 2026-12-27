"""Bring to this machine what a GitHub workflow built for a tag, once it proves to be that.

GitHub's signed proof of origin (artifact attestations) needs a public repository or the Enterprise plan.
What there is on every plan is GitHub's own record: the run says its workflow, tag and commit, and the
artifact, which nobody can change afterwards, its SHA-256.
"""
import hashlib
import io
import json
import subprocess as sp
import zipfile

REPOSITORY = "koecode-ai/koecode"
# What each answer has depends on it, and gh asks for an older one.
API_VERSION = ("-H", "X-GitHub-Api-Version: 2026-03-10")


def gh(path, **query):
    fields = [arg for name, value in query.items() for arg in ("-f", f"{name}={value}")]
    return sp.check_output(["gh", "api", *API_VERSION, "--method", "GET", f"repos/{REPOSITORY}/{path}", *fields])


def tag_commit(tag):
    """The commit of a tag, which must be the one checked out: its version and public keys are what the build has."""
    found = sp.run(["git", "rev-parse", "--verify", "--quiet", "--end-of-options", f"refs/tags/{tag}^{{commit}}"],
                   stdout=sp.PIPE, text=True)
    if found.returncode:
        raise ValueError(f"there is no tag {tag} here: fetch it with git fetch --tags")
    commit = found.stdout.strip()
    if sp.check_output(["git", "rev-parse", "HEAD"], text=True).strip() != commit:
        raise ValueError(f"this checkout is not {tag}: check it out first")
    return commit


def finished(run, apart):
    """Whether everything in a run went well but, at most, the jobs named apart."""
    if run["conclusion"] == "success":
        return True
    found = json.loads(gh(f"actions/runs/{run['id']}/jobs", filter="all", per_page=100))
    # A job that was not run again keeps its result from an earlier attempt.
    last = {job["name"]: job["conclusion"] for job in sorted(found["jobs"], key=lambda job: job["run_attempt"])}
    return found["total_count"] == len(found["jobs"]) and all(
        name in apart or conclusion in ("success", "skipped") for name, conclusion in last.items())


def fetch(workflow, artifact, tag, folder, run_id=None, known=None, newest=False, apart=()):
    """Unpacks into folder the artifact that the workflow left for the tag, from the given run if there is one.

    With several, `known` is the id of the one wanted, and `newest` takes the last. Without either it refuses to choose.
    `apart` are the jobs whose failure says nothing about the artifact. Returns its origin."""
    commit = tag_commit(tag)
    path = f".github/workflows/{workflow}"
    runs = json.loads(gh(f"actions/workflows/{workflow}/runs", head_sha=commit, status="completed", per_page=100))
    runs = [r for r in runs["workflow_runs"] if (r["path"], r["head_branch"], r["head_sha"], r["event"], r["status"])
            == (path, tag, commit, "workflow_dispatch", "completed") and run_id in (None, r["id"]) and finished(r, apart)]
    if not runs:
        raise ValueError(f"{workflow} has no successful run on {tag} ({commit[:12]}) in {REPOSITORY}")
    # A run may be of other pieces, and one run again whole has an artifact per attempt.
    found = [(a, run) for run in runs for a in
             json.loads(gh(f"actions/runs/{run['id']}/artifacts", name=artifact, per_page=100))["artifacts"]
             if a["name"] == artifact and known in (None, a["id"])]
    if len(found) > 1 and not newest:
        raise ValueError(f"{tag} has {len(found)} builds of {artifact}: say with --from which one was tried")
    chosen, run = max(found, key=lambda one: one[0]["created_at"], default=(None, None))
    if not chosen or chosen["expired"]:
        raise ValueError(f"no run of {workflow} on {tag} still has {artifact}")
    data = gh(f"actions/artifacts/{chosen['id']}/zip")
    if chosen["digest"] != "sha256:" + hashlib.sha256(data).hexdigest():
        raise ValueError(f"{artifact} is not the file that GitHub recorded in {run['html_url']}")
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        for name in archive.namelist():
            if "/" in name or "\\" in name or name.startswith("."):
                raise ValueError(f"unexpected {name} in {artifact}")
        archive.extractall(folder)
    by, again = run["actor"]["login"], run["triggering_actor"]["login"]
    return {"tag": tag, "commit": commit, "run": run["html_url"], "id": run["id"], "artifacts": {artifact: chosen["id"]},
            "by": by if by == again else f"{by}, and run again by {again}"}
