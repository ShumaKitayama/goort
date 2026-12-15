"""Public 400/404 calibration. Only disposable copies receive the two probe branches."""
import os
import shutil
import subprocess
import tempfile
from copy import deepcopy
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import Request, urlopen

from schedule import TASKS
from scorer import require, strict_json
from smoke import port, serve

RULES = TASKS["T-A"]["typed_errors"]
MEDIA = "application/problem+json"
ROUTE = "/tenants/{tenantId}/tasks"


def instrument(backend, arm):
    source = backend / "internal/tasks/routes.go"
    text = source.read_text()
    if arm == "C":
        start = text.index("tid := ctx.TenantID()")
        text = text[:start] + '''if ctx.TenantID() == "tenant-alpha" {
            return ListTasksOut{}, goort.Fail("invalid")
        }
        return ListTasksOut{}, goort.Fail("missing")
}

''' + text[text.index("// NewApp"):]
        text = text.replace('Permission: "tasks:read",', '''Permission: "tasks:read",
            Errors: []goort.ErrorSpec{
                {Code: "invalid", Status: 400, Title: "Invalid task"},
                {Code: "missing", Status: 404, Title: "Task not found"},
            },''')
    else:
        start = text.index("return &ListTasksResponse{")
        text = text[:start] + '''if in.TenantID == "tenant-alpha" {
            return nil, &taskProblem{ErrorModel: huma.ErrorModel{Status: 400, Title: "Bad Request", Detail: "Invalid task"}, Code: "invalid"}
        }
        return nil, &taskProblem{ErrorModel: huma.ErrorModel{Status: 404, Title: "Not Found", Detail: "Task not found"}, Code: "missing"}
}

type taskProblem struct {
    huma.ErrorModel
    Code string `json:"code"`
}

func problemResponse(status int, code, detail string) *huma.Response {
    return &huma.Response{
        Description: http.StatusText(status),
        Content: map[string]*huma.MediaType{
            "application/problem+json": {Schema: &huma.Schema{
                Type: "object",
                Required: []string{"status", "code", "detail"},
                Properties: map[string]*huma.Schema{
                    "status": {Type: "integer", Enum: []any{status}},
                    "code": {Type: "string", Enum: []any{code}},
                    "detail": {Type: "string", Enum: []any{detail}},
                    "title": {Type: "string"},
                },
            }},
        },
    }
}

''' + text[text.index("// NewApp"):]
        text = text.replace("[]int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden},",
                            '''[]int{http.StatusUnauthorized, http.StatusForbidden},
            Responses: map[string]*huma.Response{
                "400": problemResponse(400, "invalid", "Invalid task"),
                "404": problemResponse(404, "missing", "Task not found"),
            },''')
    source.write_text(text)
    subprocess.run(["gofmt", "-w", source], check=True)


def normalize(arm, contract, operation, expected, status, media, body):
    rule = RULES["application"]
    require(expected in (400, 404) and status == expected and media == MEDIA)
    code = RULES["codes"][str(expected)]
    field = rule["description_field"][arm]
    response = operation["responses"][str(expected)]
    schema = response["content"][MEDIA]["schema"]
    require(type(body) is dict and type(body["status"]) is int and body["status"] == expected)
    require(body["code"] == code and type(body[field]) is str and body[field].strip())
    values = {"status": expected, "code": code, field: body[field]}
    if arm == "C":
        # GOort shares 400 with decoder errors. Require exactly one matching domain branch.
        branches = schema.get("oneOf", [schema])
        matches = [b for b in branches if b["allOf"][1]["properties"]["code"]["const"] == code]
        require(len(matches) == 1)
        ref, specific = matches[0]["allOf"]
        require(ref == {"$ref": "#/components/schemas/ProblemDetails"})
        base = contract["components"]["schemas"]["ProblemDetails"]
        values["type"] = body["type"]
        require(type(body["type"]) is str and body["type"].strip())
    else:
        base = specific = schema
    require(base["type"] == specific["type"] == "object")
    require(set(values) <= set(specific["required"]))
    for key, value in values.items():
        require(base["properties"][key]["type"] == ("integer" if key == "status" else "string"))
        prop = specific["properties"][key]
        require(prop["const"] == value if arm == "C" else prop["enum"] == [value])
    return code, body[field]


def verify(arm, contract, expected, response):
    operation = contract["paths"][ROUTE]["get"]
    body = strict_json(response.read())
    args = dict(arm=arm, contract=contract, operation=operation, expected=expected,
                status=response.status, media=response.headers.get_content_type(), body=body)
    result = normalize(**args)
    require(result == (RULES["codes"][str(expected)], RULES["application"]["public_examples"][str(expected)]))
    field = RULES["application"]["description_field"][arm]
    invalid = [dict(operation={"responses": {}}), dict(status=500), dict(media="text/plain")]
    for key, wrong in (("status", 500), ("code", "other"), (field, "wrong explanation")):
        invalid.append(dict(body=body | {key: wrong}))
        invalid.append(dict(body={k: v for k, v in body.items() if k != key}))
        changed = deepcopy(operation)
        schema = changed["responses"][str(expected)]["content"][MEDIA]["schema"]
        for branch in schema.get("oneOf", [schema]):
            if arm == "C":
                branch["allOf"][1]["properties"][key]["const"] = wrong
            else:
                branch["properties"][key]["enum"] = [wrong]
        invalid.append(dict(operation=changed))
    invalid.append(dict(body=body | {field: " ", "message": "fallback"}))
    for change in invalid:
        try:
            normalize(**(args | change))
        except (ValueError, KeyError):
            continue
        raise ValueError("accepted inconsistent application error")
    print(f"T-A {arm} {expected} {result[0]} via {field}, declaration and wire negatives OK", flush=True)


def check(arm, starter):
    env = {**os.environ, "GOWORK": "off", "GOPROXY": "off"}
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(tmp)
        backend = work / "backend"
        shutil.copytree(starter / "backend", backend, ignore=shutil.ignore_patterns(".goort"))
        instrument(backend, arm)
        binary = work / "server"
        subprocess.run(["go", "build", "-mod=readonly", "-o", binary, "./cmd/server"],
                       cwd=backend, env=env, check=True, timeout=120)
        if arm == "C":
            subprocess.run([starter / "bin/goort", "gen", "openapi", "--dir=backend",
                            "--entrypoint=tasks-api", "--auth-scheme=bearer", "--out=openapi.json"],
                           cwd=work, env=env, check=True, timeout=120)
            contract = strict_json((work / "openapi.json").read_bytes())
        else:
            contract = strict_json(subprocess.check_output([binary, "--dump-openapi"], timeout=10))
        address = port()
        with serve([binary, f"--addr=127.0.0.1:{address}"], work, address):
            for tenant, expected in (("alpha", 400), ("beta", 404)):
                request = Request(f"http://127.0.0.1:{address}/tenants/tenant-{tenant}/tasks")
                request.add_header("Authorization", f"Bearer fixture-token-{tenant}-reader")
                try:
                    with urlopen(request, timeout=5):
                        raise ValueError("expected application error")
                except HTTPError as response:
                    with response:
                        verify(arm, contract, expected, response)
