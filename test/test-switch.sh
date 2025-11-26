#!/bin/bash

# Test script for db-proxy switch functionality

echo "=== DB Proxy Switch Test ==="
echo

# Auth token (use test123 for local testing)
AUTH_TOKEN="${AUTH_TOKEN:-test123}"

# 1. Check initial status
echo "1. Initial status:"
curl -s http://localhost:8080/status | jq .
echo

# 2. Start continuous queries in background
echo "2. Starting continuous queries (10 queries)..."
for i in {1..10}; do
  (PGPASSWORD=test123 psql -h localhost -p 5432 -U postgres -c "SELECT $i as test, pg_sleep(0.5);" > /dev/null 2>&1 && echo "Query $i: SUCCESS" || echo "Query $i: FAILED") &
done

sleep 0.2

# 3. Trigger pause (with auth)
echo "3. Triggering PAUSE..."
START=$(date +%s%N)
curl -s -X POST -H "Authorization: Bearer $AUTH_TOKEN" http://localhost:8080/pause | jq .
echo

# 4. Wait a bit (simulating PgBouncer reconfigure time)
echo "4. Simulating backend switch (waiting 500ms)..."
sleep 0.5

# 5. Trigger resume (with auth)
echo "5. Triggering RESUME..."
curl -s -X POST -H "Authorization: Bearer $AUTH_TOKEN" http://localhost:8080/resume | jq .
END=$(date +%s%N)
echo

# 6. Calculate downtime
DOWNTIME_NS=$((END - START))
DOWNTIME_MS=$((DOWNTIME_NS / 1000000))
echo "Total pause duration: ${DOWNTIME_MS}ms"
echo

# 7. Wait for all queries to finish
echo "7. Waiting for all queries to complete..."
wait

# 8. Check final status
echo
echo "8. Final status:"
curl -s http://localhost:8080/status | jq .
echo

echo "=== Test Complete ==="
