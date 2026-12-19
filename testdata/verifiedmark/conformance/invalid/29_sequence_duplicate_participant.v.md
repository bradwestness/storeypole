# Duplicate sequence participant alias

## Permissions
- Only: `pure`

## Sequence: Duplicate alias
```mermaid
sequenceDiagram
    participant Api as orders/api
    participant Api as billing/api
    Api->>Api: ping()
```
