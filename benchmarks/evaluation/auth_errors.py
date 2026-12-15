"""Public T-A calibration for the two pinned problem+json contract shapes."""
from copy import deepcopy

from schedule import TASKS
from scorer import require, strict_json

RULES = TASKS["T-A"]["typed_errors"]
MEDIA = RULES["auth_media"]


def normalize(arm, contract, operation, expected, status, media, body):
    """Use the assigned arm and expected case, never a candidate-selected fallback."""
    require(arm in ("A", "B", "C") and expected in (401, 403))
    require(status == expected and media == MEDIA and type(body) is dict)
    rule = RULES["auth"][str(expected)]
    title = rule["title"]
    response = operation["responses"][str(expected)]
    require(response["description"] == title)
    schema = response["content"][MEDIA]["schema"]
    model = RULES["auth_profiles"][arm]
    ref = {"$ref": "#/components/schemas/" + model}
    base = contract["components"]["schemas"][model]
    require(base["type"] == "object")
    types = {"status": "integer", "title": "string", "detail": "string"}
    require(type(body["status"]) is int and body["status"] == expected)
    require(body["title"] == title)
    detail = body[RULES["auth_description"]]
    require(type(detail) is str and detail.strip())
    if arm == "C":
        types.update(code="string", type="string")
        shared, specific = schema["allOf"]
        require(shared == ref and specific["type"] == "object")
        constants = dict(status=expected, title=title, code=rule["code"], type=rule["type"])
        require(set(constants) <= set(specific["required"]))
        for field, value in constants.items():
            require(specific["properties"][field]["const"] == value and body[field] == value)
    else:
        require(schema == ref and "code" not in body and "code" not in base["properties"])
    for field, kind in types.items():
        require(base["properties"][field]["type"] == kind)
    return RULES["codes"][str(expected)]


def verify(arm, path, expected, status, media, raw):
    contract = strict_json((path / "contracts/openapi.json").read_bytes())
    operation = contract["paths"]["/tenants/{tenantId}/tasks"]["get"]
    body = strict_json(raw)
    args = dict(arm=arm, contract=contract, operation=operation, expected=expected,
                status=status, media=media, body=body)
    meaning = normalize(**args)
    missing = deepcopy(operation)
    del missing["responses"][str(expected)]
    wrong_schema = deepcopy(contract)
    model = RULES["auth_profiles"][arm]
    wrong_schema["components"]["schemas"][model]["properties"]["detail"]["type"] = "integer"
    wrong = 403 if expected == 401 else 401
    bad = [dict(operation=missing), dict(contract=wrong_schema),
           dict(status=wrong), dict(media="application/json")]
    for change in (dict(status=wrong), dict(title=RULES["auth"][str(wrong)]["title"]),
                   dict(code="WRONG"), dict(detail="  "), dict(detail=123)):
        bad.append(dict(body=body | change))
    fields = ["detail", "title", "status"]
    if arm == "C":
        fields.extend(["code", "type"])
    for field in fields:
        bad.append(dict(body={k: v for k, v in body.items() if k != field}))
    if arm == "C":
        changed = deepcopy(operation)
        schema = changed["responses"][str(expected)]["content"][MEDIA]["schema"]
        schema["allOf"][1]["properties"]["code"]["const"] = "WRONG"
        bad.append(dict(operation=changed))
    for invalid in bad:
        try:
            normalize(**(args | invalid))
        except (KeyError, ValueError):
            continue
        raise ValueError("accepted invalid public auth evidence")
    return meaning
