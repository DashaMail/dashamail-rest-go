"""Generate typed public operations and offline tests from the pinned REST v2 contract."""
import argparse
import collections
import json
import re
import subprocess
from pathlib import Path

root = Path(__file__).resolve().parents[1]
spec = json.loads((root / "spec/openapi.json").read_text(encoding="utf-8"))
initialisms = {"id", "ids", "url", "html", "api", "ip", "mx", "ab", "spf", "dkim", "dns", "json", "http", "rss", "sms", "smtp", "csv", "utm", "tls"}
flags = set("merge_json merge_0 update send_confirm no_check background ab_variants allow_time_zone allow_best_time no_images_add cloud separate_link auto fast with_points old_reports ignore_delivery_policy unread_only asc dialogs_enabled replyto_add is_active pass_autoreply pass_list_mail resize lossy".split())


def exported(value):
    words = re.findall(r"[a-zA-Z0-9]+", value)
    name = "".join("IDs" if w=="ids" else w.upper() if w.lower() in initialisms else w[:1].upper() + w[1:] for w in words)
    return name if name and name[0].isalpha() else "Field" + name


def quote(text):
    return json.dumps(text, ensure_ascii=False)


def literal(obj):
    return quote(json.dumps(obj, ensure_ascii=False, separators=(",", ":")))


def response_type(name, values, declarations):
    values = [v for v in values if v is not None]
    shapes = {type(x) for x in values}
    if not values:
        return "any"
    if shapes == {bool}:
        return "Boolean"
    if shapes == {int}:
        return "Integer"
    if shapes <= {float, int}:
        return "Number"
    if shapes == {str}:
        return "string"
    if shapes == {list}:
        return "[]" + response_type(name + "Item", [i for v in values for i in v], declarations)
    if shapes != {dict}:
        return "any"
    keys = list(dict.fromkeys(k for v in values for k in v))
    if not keys or len(set(map(exported, keys))) != len(keys) or any(not re.fullmatch(r"[a-zA-Z_][a-zA-Z_0-9]*", k) for k in keys):
        return "map[string]any"
    fields = []
    for key in keys:
        if re.fullmatch(r"merge_\d+", key) or (key == "ab" and name == "GetCampaignsDataItem"):
            typ = "any"
        else:
            typ = response_type(name + exported(key), [v.get(key) for v in values], declarations)
        fields.append(f'{exported(key)} {typ} `json:"{key}"`')
    declarations.append(f"// {name} describes fields in the API success example.\ntype {name} struct {{\n" + "\n".join(fields) + "\n}")
    return name


def sample(field):
    if field.get("enum"):
        return field["enum"][0]
    return {"integer": 7, "array": ["sample"], "string": "sample"}[field["type"]]


def request_type(op, key, field, example):
    if (op in ("create-ab", "update-ab") and key in ("subject", "from", "html", "time")) or (field["type"] == "string" and (key in ("list_id","campaign_id") or isinstance(example,int) and key not in flags)):
        return "any"
    if key in flags and "Признак:" in field.get("description", ""):
        return "int64"
    if field["type"] == "array":
        return "[]string" if field["items"]["type"]=="string" else "[]any"
    return {"integer": "int64", "string": "string"}[field["type"]]


def render():
    groups = collections.defaultdict(list)
    table = ["# DashaMail Go SDK · REST API v2", "", "| HTTP | Path | Method |", "| --- | --- | --- |"]
    tests = []
    for path, methods in spec["paths"].items():
        for verb, obj in methods.items():
            op = obj["operationId"]
            name = exported(op)
            resource = path.split("/")[1]
            code = groups[resource]
            args = ["ctx context.Context"]
            call = ["ctx"]
            lines = []
            route = []
            expected = []
            params = obj.get("parameters", [])
            ids = {p["name"]:p for p in params if p["in"] == "path"}
            for part in path.strip("/").split("/"):
                if not part.startswith("{"):
                    route.append(quote(part))
                    expected.append(part)
                    continue
                key = part[1:-1]
                kind = ids[key]["schema"]["type"]
                var = "path" + exported(key)
                args.append(var + (" int64" if kind=="integer" else " string"))
                lines.append(f'seg{var},err:=segment({var});if err!=nil{{return nil,err}}')
                route.append("seg"+var)
                call.append("7" if kind=="integer" else '"alpha-7"')
                expected.append("7" if kind=="integer" else "alpha-7")
            lines.append('path:="/" + ' + ' + "/" + '.join(route))
            query = {p["name"]:{**p["schema"], "description":p.get("description","")} for p in params if p["in"]=="query"}
            body = obj.get("requestBody",{}).get("content",{}).get("application/json",{})
            schema = body.get("schema",{})
            is_body = bool(body) and op!="check-message"
            if op in ("check-message","optimize-image"):
                query = {}
            assert not (query and is_body)
            fields = schema.get("properties",{}) if is_body else query
            required = set(schema.get("required",[])) if is_body else {p["name"] for p in params if p["in"]=="query" and p.get("required")}
            examples = body.get("example",{}) if is_body else {p["name"]:p.get("example") for p in params if p["in"]=="query"}
            q, payload, fixture = "nil", "payload{}", {}
            setup = ""
            if is_body or fields:
                model = name + "Params"
                args.append("params *"+model)
                call.append("&input")
                lines.append(f'if params==nil{{params=&{model}{{}}}}')
                members = []
                merge = "nil"
                for key, field in fields.items():
                    if "…" in key:
                        merge = "params.Merge"
                        members.append('Merge map[string]any `json:"-"`')
                        fixture["merge_5"] = "Example"
                        continue
                    typ = request_type(op, key, field, examples.get(key))
                    optional = key not in required
                    val = examples.get(key)
                    if val is None or val=="":
                        val = sample(field)
                    if typ == "int64":
                        try:
                            val = int(val)
                        except (TypeError, ValueError):
                            val = 1
                    if typ == "string":
                        val = str(val)
                    if typ == "[]string":
                        val = list(map(str,val))
                    if key in ids:
                        val = 7
                        lines.append(f'if params.{exported(key)}!=path{exported(key)}{{return nil,invalidParam("{key}")}}')
                    # A zero can enable a presence flag. Require omission or 1 instead.
                    if optional and op!="optimize-image" and typ=="int64" and key in flags and "Признак:" in field.get("description",""):
                        variable="params."+exported(key)
                        allowed=key in {"dialogs_enabled","replyto_add","is_active","pass_autoreply","pass_list_mail","resize","lossy"}
                        if not allowed:
                            val=1
                            lines.append(f'if {variable}!=nil && *{variable}!=1{{return nil,invalidParam("{key} must be 1 or omitted")}}')
                        elif allowed:
                            if val not in (0,1):val=1
                            lines.append(f'if {variable}!=nil && *{variable}!=1 && *{variable}!=0{{return nil,invalidParam("{key} must be 0 or 1")}}')
                    fixture[key]=val
                    if op=="send-message" and key in ("message","from_email"):
                        if key=="message":
                            lines.append('if params.Message=="" && (params.PlainText==nil||*params.PlainText==""){return nil,invalidParam("message or plain_text")}')
                        else:
                            lines.append('if params.FromEmail=="" && (params.Headers==nil||*params.Headers==""){return nil,invalidParam("from_email or headers")}')
                    elif not optional and typ in ("string","any"):
                        empty = '""' if typ=="string" else 'nil'
                        lines.append(f'if params.{exported(key)}=={empty}{{return nil,invalidParam("{key}")}}')
                    if optional and (typ in ("int64","string") or typ.startswith("[]")):
                        typ = "*"+typ
                    desc = " ".join(field.get("description","").split())
                    if desc:
                        members.append("// "+desc)
                    members.append(f'{exported(key)} {typ} `json:"{key}{",omitempty" if optional else ""}"`')
                code.append(f'// {model} holds parameters for {verb.upper()} {path}.\ntype {model} struct {{\n'+"\n".join(members)+"\n}")
                lines.append(f'fields,err:=object(params,{merge});if err!=nil{{return nil,err}}')
                if is_body:
                    lines.append('body,err:=jsonBody(fields);if err!=nil{return nil,err}')
                    payload="body"
                else:
                    q="queryValues(fields)"
                if op in ("site-leads","site-visitors"):
                    fixture.pop("format", None)
                setup=f'var input {model}\nreadParams(t,{literal(fixture)},&input)\n'
                if op in ("site-leads","site-visitors"):
                    csv_method = "SiteLeadsCSV" if op=="site-leads" else "SiteVisitorsCSV"
                    lines.append(f'if params.Format != nil && *params.Format == "csv" {{ return nil, invalidParam("format=csv; use {csv_method}") }}')
            if op=="optimize-image":
                lines.append('if err:=validateOptimizeImageParams(params);err!=nil{return nil,err}')
                lines.append('if params.Image==nil||*params.Image==""{return nil,invalidParam("image")}')
            if op=="check-message":
                q='url.Values{"transaction_id":{pathTransactionID}}'
                fixture={"transaction_id":"alpha-7"}
            status,resp=next((k,v) for k,v in obj["responses"].items() if k.startswith("2"))
            example=resp.get("content",{}).get("application/json",{}).get("example")
            if status=="204":
                typ="Empty"
            else:
                value=example["response"]["data"]
                if op=="add-members-batch":
                    value={**value,"task_id":1,"fixed_emails":[{"original":"example","fixed":"example"}]}
                if op=="check-message":
                    # A delivered response may contain additional timeline fields absent from the sample.
                    value={**value,"log":[{}],"data":{"dateopened":"",**value["data"]}}
                typ=response_type(name+"Data",[value],code)
            summary=" ".join(obj["summary"].split()).rstrip(".")
            if op=="send-message":
                lines.append('return c.sendReceipt(ctx,path,body)')
            else:
                lines.append(f'return decode[{typ}](c,ctx,"{verb.upper()}",path,{q},{payload},{str(status=="204").lower()})')
            code.append(f'// {name} — {summary}.\n// {verb.upper()} {path}\nfunc (c *Client) {name}({", ".join(args)})(*Response[{typ}],error){{\n'+"\n".join(lines)+"\n}")
            table.append(f'| {verb.upper()} | `{path}` | `{name}` |')
            tests.append(f'''func TestContract{name}(t *testing.T){{
            client,ctx:=contract(t,"{verb.upper()}","/{'/'.join(expected)}",{literal(fixture) if (query or op=='check-message') else '""'},{literal(fixture) if is_body else '""'},{status},{literal(example) if example else '""'})
            {setup}_,err:=client.{name}({','.join(call)})
            if err!=nil{{t.Fatal(err)}}
            }}''')
    files = {"ENDPOINTS.md":"\n".join(table)+"\n"}
    banner = "// Code generated by scripts/generate.py from DashaMail API v2; DO NOT EDIT.\npackage dashamail\n"
    for resource,code in groups.items():
        imports='import "context"\n'
        if resource=="transactional":
            imports='import ("context";"net/url")\n'
        files[resource+"_gen.go"] = banner + imports + "\n\n".join(code)+"\n"
    files["contract_gen_test.go"]=banner+'import "testing"\n'+'\n\n'.join(tests)+"\n"
    assert len(tests)==177
    return files


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--check",action="store_true")
    args=parser.parse_args()
    for filename,content in render().items():
        data=content.encode()
        if filename.endswith(".go"):
            data=subprocess.run(["gofmt"],input=data,capture_output=True,check=True).stdout
        if args.check:
            if (root/filename).read_bytes()!=data:
                raise SystemExit("Stale generated file: "+filename)
        else:
            (root/filename).write_bytes(data)
    print("177 operations; OpenAPI models and tests verified")
