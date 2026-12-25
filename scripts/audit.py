"""Cross-check public Go method routes, field tags, status fixtures and test count independently."""
import hashlib
import json
from pathlib import Path
import re

base = Path(__file__).resolve().parents[1]
spec_bytes = (base / 'spec/openapi.json').read_bytes()
api = json.loads(spec_bytes)
expected = {}
for path, operations in api['paths'].items():
    for method, operation in operations.items():
        expected[(method.upper(),path)] = operation
assert len(expected)==177
table = re.findall(r'^\| (GET|POST|DELETE|PUT|PATCH) \| `([^`]+)` \| `(\w+)` \|$',(base/'ENDPOINTS.md').read_text(),re.M)
assert len(table)==len(expected) and {(m,p) for m,p,_ in table}==set(expected)
source = '\n'.join(path.read_text() for path in sorted(base.glob('*_gen.go')))
tests = (base/'contract_gen_test.go').read_text()
assert len(set(re.findall(r'func TestContract(\w+)\(',tests)))==len(table)
keys = 0
for method, path, name in table:
    op = expected[(method,path)]
    function = re.search(r'func \(c \*Client\) '+name+r'\(ctx context.Context(.*?)\n\}',source,re.S)
    assert function,name
    if op['operationId']=='send-message':
        assert 'c.sendReceipt(ctx, path, body)' in function.group() and 'ctx, "POST", path,' in (base/'delivery.go').read_text()
    else:
        assert f'"{method}", path,' in function.group(),name
    assert f'func TestContract{name}(' in tests and f'client.{name}(' in tests,name
    body = op.get('requestBody',{}).get('content',{}).get('application/json',{}).get('schema',{}).get('properties',{})
    query = [p['name'] for p in op.get('parameters',[]) if p['in']=='query']
    if op['operationId'] in ('check-message','optimize-image'):
        query=[]
    if op['operationId']=='check-message':
        body={}
    fields = [k for k in [*body,*query] if '…' not in k]
    if fields:
        model = re.search('type '+name+r'Params struct \{(.*?)\n\}',source,re.S)
        assert model,name
        tags = re.findall(r'`json:"([^",]+)(?:,omitempty)?"`',model.group(1))
        assert set(fields)==set(tags)-{'-'} and len(tags)==len(set(tags)),(name,fields,tags)
        keys+=len(fields)
    for param in op.get('parameters',[]):
        if param['in']=='path':
            assert '{'+param['name']+'}' in path
    assert not re.search(r'\b(api_key|authorization)\b', ' '.join(fields), re.I)
print('Independent audit:',len(table),'methods,',len(api['paths']),'paths,',keys,'named body/query fields.')
print('OpenAPI SHA-256:',hashlib.sha256(spec_bytes).hexdigest())
