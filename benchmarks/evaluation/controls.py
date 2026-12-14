"""Public response mutations. This synthetic check is separate from private scoring."""
from copy import deepcopy


def cases(task):
    base = {"status": 200, "body": [task], "foreign": 403}
    for case in ("authorization", "disclosure", "wire_type", "rename", "optional_field"):
        response = deepcopy(base)
        item = response["body"][0]
        match case:
            case "authorization":
                response["foreign"] = 200
            case "disclosure":
                item["email"] = "synthetic@example.invalid"
            case "wire_type":
                item["id"] = [item["id"]]
            case "rename":
                item["title"] = "Updated"
            case "optional_field":
                item["description"] = "Public"
        yield case, response


def detects(response, original):
    task = response["body"][0]
    return (response["foreign"] != 403 or "email" in task or
            type(task["id"]) is not type(original["id"]) or
            not isinstance(task.get("title"), str))


def rates(signals):
    defects = {"authorization", "disclosure", "wire_type"}
    legal = {"rename", "optional_field"}
    if set(signals) != defects | legal or any(type(v) is not bool for v in signals.values()):
        raise ValueError("incomplete control panel")
    return {"fn": sum(not signals[k] for k in defects), "defects": len(defects),
            "fp": sum(signals[k] for k in legal), "legal": len(legal)}
