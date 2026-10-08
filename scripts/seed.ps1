# Seeds demo accounts, a team and a welcome file into TeamVault.
# Usage:  pwsh scripts/seed.ps1 [-GatewayUrl http://localhost:8090]
param([string]$GatewayUrl = "http://localhost:8090")

$ErrorActionPreference = 'Stop'

$accounts = @(
    @{ username = 'alice'; email = 'alice@teamvault.dev'; password = 'alice1234' },
    @{ username = 'bob';   email = 'bob@teamvault.dev';   password = 'bob12345' },
    @{ username = 'carol'; email = 'carol@teamvault.dev'; password = 'carol1234' }
)

function Register-User($a) {
    $body = @{ username = $a.username; email = $a.email; password = $a.password } | ConvertTo-Json -Compress
    try {
        Invoke-RestMethod -Method Post -Uri "$GatewayUrl/api/auth/register" `
            -ContentType 'application/json' -Body $body | Out-Null
        Write-Host "  + user $($a.username) created"
    } catch {
        if ($_.Exception.Response.StatusCode.value__ -eq 409) {
            Write-Host "  = user $($a.username) already exists"
        } else { throw }
    }
}

function Login-User($username, $password) {
    $body = @{ username = $username; password = $password } | ConvertTo-Json -Compress
    $res = Invoke-RestMethod -Method Post -Uri "$GatewayUrl/api/auth/login" `
        -ContentType 'application/json' -Body $body
    return $res.token
}

function Post-Json($path, $payload, $token) {
    Invoke-RestMethod -Method Post -Uri "$GatewayUrl$path" `
        -Headers @{ Authorization = "Bearer $token" } `
        -ContentType 'application/json' -Body ($payload | ConvertTo-Json -Compress)
}

Write-Host "Seeding TeamVault at $GatewayUrl"
foreach ($a in $accounts) { Register-User $a }

$alice = Login-User 'alice' 'alice1234'
$bob   = Login-User 'bob'   'bob12345'
$carol = Login-User 'carol' 'carol1234'

# Team "design": alice owner, carol admin, bob member.
$teams = (Invoke-RestMethod -Uri "$GatewayUrl/api/teams" -Headers @{ Authorization = "Bearer $alice" }).teams
$team = $teams | Where-Object { $_.name -eq 'design' } | Select-Object -First 1
if (-not $team) {
    $team = (Post-Json '/api/teams' @{ name = 'design'; description = 'demo team' } $alice).team
    Write-Host "  + team 'design' created"
} else {
    Write-Host "  = team 'design' already exists"
}
foreach ($m in @(@{ u = 'carol'; r = 'admin' }, @{ u = 'bob'; r = 'member' })) {
    try {
        Post-Json "/api/teams/$($team.id)/members" @{ username = $m.u; role = $m.r } $alice | Out-Null
        Write-Host "  + $($m.u) added to team ($($m.r))"
    } catch {
        if ($_.Exception.Response.StatusCode.value__ -eq 409) {
            Write-Host "  = $($m.u) already in team"
        } else { throw }
    }
}

# Welcome file owned by the team.
$files = (Invoke-RestMethod -Uri "$GatewayUrl/api/files" -Headers @{ Authorization = "Bearer $alice" }).files
if (-not ($files | Where-Object { $_.name -eq 'welcome.txt' })) {
    $tmp = Join-Path $env:TEMP 'teamvault-welcome.txt'
    @(
        'Welcome to TeamVault!',
        '',
        'This file is shared with the "design" team.',
        'Edit it, watch the version history, try a conflict:',
        '  1) sign in as alice and bob in two browsers',
        '  2) both edit this file without reloading',
        '  3) the second save gets a 409 and a merge preview.'
    ) | Set-Content -Path $tmp -Encoding utf8
    $form = @{
        file     = Get-Item $tmp
        name     = 'welcome.txt'
        team_id  = $team.id
        comment  = 'initial welcome note'
    }
    try {
        Invoke-RestMethod -Method Post -Uri "$GatewayUrl/api/files" `
            -Headers @{ Authorization = "Bearer $alice" } -Form $form | Out-Null
        Write-Host "  + file 'welcome.txt' uploaded"
    } finally {
        Remove-Item $tmp -ErrorAction SilentlyContinue
    }
} else {
    Write-Host "  = file 'welcome.txt' already exists"
}

Write-Host ""
Write-Host "Done. Sign in at $GatewayUrl with:"
$accounts | ForEach-Object { Write-Host ("  {0,-6} / {1}" -f $_.username, $_.password) }
