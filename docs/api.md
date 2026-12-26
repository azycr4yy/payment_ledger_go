# HTTP API

[Home](../README.md) · [OpenAPI 3.0](openapi.yaml)

The local base URL is `http://localhost:8081`. Send JSON with `Content-Type: application/json`. Use integer minor units for money. For example, `2500` means ₹25.00 in INR or $25.00 in USD. Unknown request fields are rejected.

| Method and route | Access | Example request | Success |
|---|---|---|---|
| `GET /healthz` | Public | No body | 200, empty body if PostgreSQL responds |
| `POST /users` | Public | `{"email":"alice@example.org","name":"Alice"}` | 201 · `{"user_id":1,"api_key":"lk_…"}` |
| `POST /accounts` | Bearer | `{"currency":"INR"}` | 201 · `{"acc_no":3}` |
| `GET /accounts/{acc_no}` | Bearer | No body | 200 · `{"acc_no":3,"user_id":1,"acc_type":"user","currency":"INR","balance":7500}` |
| `POST /deposits` | Bearer + key | `{"acc_no":3,"amount":10000}` | 201 · `{"journal_id":1}` |
| `POST /transfers` | Bearer + key | `{"from":3,"to":4,"amount":2500}` | 201 · `{"journal_id":2}` |

Save the API key when registering. The server stores its hash and returns the key only once. Send `Authorization: Bearer <api_key>` on protected routes. The key determines the owner of a new account. You may read or deposit into your own accounts and send to another user's account of the same currency. INR and USD are seeded.

## Try a transfer

Run this PowerShell example with the API running. It uses two new accounts owned by the same user and prints the balance after replaying a transfer.

```powershell
$base = 'http://localhost:8081'
function Invoke-LedgerPost($path, $data, $headers) {
    Invoke-RestMethod -Method Post -Uri "$base/$path" -ContentType 'application/json' -Headers $headers -Body ($data | ConvertTo-Json)
}
$email = "demo-$([guid]::NewGuid())@example.org"
$user = Invoke-LedgerPost 'users' @{email=$email; name='Demo'} @{}
$auth = @{Authorization="Bearer $($user.api_key)"}
$a = Invoke-LedgerPost 'accounts' @{currency='INR'} $auth
$b = Invoke-LedgerPost 'accounts' @{currency='INR'} $auth
Invoke-LedgerPost 'deposits' @{acc_no=$a.acc_no; amount=10000} ($auth + @{'Idempotency-Key'='fund-1'})
$payment = @{from=$a.acc_no; to=$b.acc_no; amount=2500}
$headers = $auth + @{'Idempotency-Key'='pay-1'}
Invoke-LedgerPost 'transfers' $payment $headers
Invoke-LedgerPost 'transfers' $payment $headers
Invoke-RestMethod -Uri "$base/accounts/$($a.acc_no)" -Headers $auth
Invoke-RestMethod -Uri "$base/accounts/$($b.acc_no)" -Headers $auth
```

Both transfer calls should return the same journal ID. The final balances should be 7,500 and 2,500 paise.

## Safe retries

Choose one `Idempotency-Key` per intended payment, up to 255 bytes after trimming whitespace. Keys are scoped to a user and shared across deposits and transfers. After a timeout, retry the same payment with the original key and fields.

- An exact replay returns 201 with the original body and `Idempotent-Replayed: true`.
- Changing the operation, account numbers or amount on a committed key returns 422.
- A rolled-back transaction leaves the key available. Use a new key for a new payment.

## Errors

Application errors have a JSON body such as `{"error":"insufficient funds"}`. Health checks and routing errors may return empty or plain-text responses.

| Status | Meaning |
|---|---|
| 400 | Invalid JSON, unknown field, invalid amount, same account, unsupported currency, or invalid idempotency key |
| 401 | Missing or invalid bearer key. The response includes `WWW-Authenticate: Bearer`. |
| 404 | Account missing or caller lacks access |
| 405 | Method unsupported on that route |
| 409 | Email already registered |
| 422 | Insufficient funds, currency mismatch, restricted system account or conflicting key reuse |
| 500 | Internal error. Use the original idempotency key if retrying a payment. |
| 503 | Health check could not reach PostgreSQL within its 2.5-second timeout or the ping failed |
