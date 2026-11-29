#!/bin/bash

START_ID=$1
END_ID=$2
TOKEN=$3

if [ -z "$START_ID" ] || [ -z "$END_ID" ]; then
  echo "Usage: $0 <start_id> <end_id> [bearer_token]"
  exit 1
fi

for ((id=START_ID; id<=END_ID; id++)); do
  echo "Cancelling transaction $id..."
  if [ -n "$TOKEN" ]; then
    curl -s -X POST "http://localhost:8080/dashboard/transactions/$id/cancel" \
         -H "Authorization: Bearer $TOKEN" \
         -w "\nHTTP Status: %{http_code}\n\n"
  else
    curl -s -X POST "http://localhost:8080/dashboard/transactions/$id/cancel" \
         -w "\nHTTP Status: %{http_code}\n\n"
  fi
done
