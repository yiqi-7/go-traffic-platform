"""Read-only acceptance for the deployed route 1 traffic source."""
import json
import sys
import time
import urllib.parse
import urllib.request

base = sys.argv[1].rstrip('/')
timeout = int(sys.argv[2]) if len(sys.argv) > 2 else 120
expected = {
    'Helsinki', 'Lapinjärvi', 'Vantaa', 'Tampere', 'Turku', 'Kuopio',
    'Jyväskylä', 'Espoo', 'Rovaniemi', 'Lappeenranta', 'Porvoo', 'Kouvola',
}

def get(path):
    with urllib.request.urlopen(base + path, timeout=30) as response:
        result = json.load(response)
    assert result['code'] == 0, result
    return result['data']

deadline = time.monotonic() + timeout
last_error = ''
while time.monotonic() < deadline:
    try:
        provider = get('/api/traffic/digitraffic')
        snapshot = provider['snapshot']
        assert provider['status']['healthy'], provider['status']
        assert len(snapshot['stations']) == 15 and len(snapshot['events']) == 30, 'waiting for all stations'
        assert expected.issubset(set(get('/api/dashboard/regions')['regions']))
        for event in snapshot['events']:
            assert event['event']['windowSeconds'] in (300, 3600), event
            assert event['event']['measurementKind'] == 'rate', event
        break
    except Exception as error:
        last_error = str(error)
        time.sleep(5)
else:
    raise SystemExit('route1 acceptance failed: ' + last_error)

print('source: 15 stations / 30 directions; regions:', ', '.join(sorted(expected)), flush=True)
for region in sorted(expected):
    query = urllib.parse.urlencode({'region': region})
    overview = get('/api/dashboard/overview?' + query)
    trend = get('/api/dashboard/trend?range=6h&metric=vehicles&' + query)
    ranking = get('/api/dashboard/intersections/top?limit=100&' + query)
    assert ranking and all(item['zone'] == region for item in ranking), (region, ranking)
    assert all(item.get('windowSeconds') in (300, 3600) for item in ranking), ranking
    assert any(point['hasData'] for point in trend['points']), (region, trend)
    assert trend['intervalSeconds'] >= max(item['windowSeconds'] for item in ranking), trend
    print(json.dumps({'region': region, 'directions': len(ranking), 'vehicles': overview['totalVehicles'], 'windowSeconds': overview.get('windowSeconds'), 'avgSpeed': overview['avgSpeed'], 'trendInterval': trend['intervalSeconds'], 'observedBuckets': sum(p['hasData'] for p in trend['points'])}, ensure_ascii=True), flush=True)

assert get('/api/health')['status'] == 'ok'
print('route1 acceptance passed', flush=True)
