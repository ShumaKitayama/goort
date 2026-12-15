"""Generate the envelope schema. scorer.evaluate also authenticates and binds each field."""
import json
from schedule import CONFIG, TASKS
from scorer import STATUS


def obj(fields):
    return dict(type="object", required=list(fields), properties=fields, additionalProperties=False)


sha = dict(type="string", pattern="^[a-f0-9]{64}$")
natural = dict(type="integer", minimum=0)
flag = dict(type=["boolean", "null"])
metric = dict(type=["number", "null"], minimum=0)
record = obj(dict(
    id=dict(type="string", pattern="^T-[ABC]-[1-5]-[ABC]$"),
    arm=dict(enum=CONFIG["arms"]), task=dict(enum=list(TASKS)),
    block=dict(type="integer", minimum=1, maximum=5), seed=dict(const=CONFIG["seed"]),
    model=sha, scorer_digest=sha, config=sha, fixture=sha, task_digest=sha,
    oracle=obj(dict(identity=dict(type="string", minLength=1), sha256=sha, protectedBaseline=sha)),
    scorer=dict(const=CONFIG["scorer"]), synthetic=dict(type="boolean"),
    status=dict(enum=sorted(STATUS)), start=natural, end=natural,
    commands=dict(type="array", items=obj(dict(command_sha256=sha, exit=dict(**natural, maximum=255)))),
    patch=sha, artifacts=obj(dict(transcript=sha, report=sha)),
    metrics=obj({k: dict(type=["integer", "null"], minimum=0) if k in CONFIG["counts"] else metric for k in CONFIG["metrics"]}),
    regressions=obj(dict.fromkeys(CONFIG["regressions"], flag)),
    checks=dict(type="object", additionalProperties=dict(type="boolean"))))
record["allOf"] = [{"if": {"properties": {"status": {"const": "completed"}, "task": {"const": t}}},
                    "then": {"properties": {"checks": obj(dict.fromkeys(
                        task["mandatory"] + task["secondary"], dict(type="boolean")))}}}
                   for t, task in TASKS.items()]
record["allOf"].append({"if": {"properties": {"status": {"not": {"const": "completed"}}}},
                        "then": {"properties": {"checks": obj({})}}})
print(json.dumps({"$schema": "https://json-schema.org/draft/2020-12/schema",
                  **obj(dict(record=record, mac=sha))}, indent=2))
