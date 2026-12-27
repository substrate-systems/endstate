# Shows on a fresh Windows runner how Endstate installs an app from a link: the disk, the record, the mark,
# the start menu and the signatures. See docs/testing/links-on-windows.md.
$ErrorActionPreference = 'Stop'
if (!$IsWindows -or $env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    throw 'This test makes Windows trust certificates of its own. It runs only on a GitHub runner.'
}

$engine = Join-Path $PSScriptRoot '../../go-engine'
$folder = Join-Path $env:RUNNER_TEMP 'signed-programs'
$null = New-Item -ItemType Directory $folder
$password = "$(New-Guid)"
# What the certificates name: lists of revoked certificates and an authority. A test serves this folder.
$server = '127.0.0.1:8417'
$served = Join-Path $folder 'served'
$null = New-Item -ItemType Directory $served
$from, $to = [DateTimeOffset]::Now.AddDays(-1), [DateTimeOffset]::Now.AddDays(1)

# New-Request asks for a certificate that signs programs, or, with -Authority, other certificates.
function New-Request([string]$subject, [switch]$Authority) {
    $key = [Security.Cryptography.RSA]::Create(2048)
    $request = [Security.Cryptography.X509Certificates.CertificateRequest]::new($subject, $key, 'SHA256', [Security.Cryptography.RSASignaturePadding]::Pkcs1)
    if ($Authority) {
        $request.CertificateExtensions.Add([Security.Cryptography.X509Certificates.X509BasicConstraintsExtension]::new($true, $false, 0, $true))
        $request.CertificateExtensions.Add([Security.Cryptography.X509Certificates.X509KeyUsageExtension]::new('KeyCertSign, CrlSign', $true))
    }
    else {
        $usage = [Security.Cryptography.OidCollection]::new()
        $null = $usage.Add('1.3.6.1.5.5.7.3.3') # signs programs
        $request.CertificateExtensions.Add([Security.Cryptography.X509Certificates.X509EnhancedKeyUsageExtension]::new($usage, $false))
    }
    $request.CertificateExtensions.Add([Security.Cryptography.X509Certificates.X509SubjectKeyIdentifierExtension]::new($request.PublicKey, $false))
    return @{ Request = $request; Key = $key }
}

function Add-Trust($certificate) {
    $roots = [Security.Cryptography.X509Certificates.X509Store]::new('Root', 'LocalMachine')
    $roots.Open('ReadWrite')
    $roots.Add([Security.Cryptography.X509Certificates.X509Certificate2]::new($certificate.RawData))
    $roots.Close()
}

# Remove-Trust takes an authority away from this Windows, also one that Windows loaded itself.
function Remove-Trust($certificate) {
    foreach ($name in 'Root', 'AuthRoot') {
        $store = [Security.Cryptography.X509Certificates.X509Store]::new($name, 'LocalMachine')
        $store.Open('ReadWrite')
        $store.Remove([Security.Cryptography.X509Certificates.X509Certificate2]::new($certificate.RawData))
        $store.Close()
    }
}

function Save-Signer($certificate) {
    $file = Join-Path $env:RUNNER_TEMP "$(New-Guid).pfx"
    [IO.File]::WriteAllBytes($file, $certificate.Export('Pfx', $password))
    return $file
}

function New-Signer([string]$subject, [switch]$Trusted) {
    $certificate = (New-Request $subject).Request.CreateSelfSigned($from, $to)
    if ($Trusted) { Add-Trust $certificate }
    return Save-Signer $certificate
}

# New-Issued gives a certificate from an authority. It names its list, and with -Issuer the address of the
# certificate of the authority.
function New-Issued([string]$subject, $by, [string]$list, [string]$issuer, [switch]$Authority) {
    $new = New-Request $subject -Authority:$Authority
    $new.Request.CertificateExtensions.Add([Security.Cryptography.X509Certificates.CertificateRevocationListBuilder]::BuildCrlDistributionPointExtension([string[]]@("http://$server/$list"), $false))
    if ($issuer) {
        $new.Request.CertificateExtensions.Add([Security.Cryptography.X509Certificates.X509AuthorityInformationAccessExtension]::new([string[]]@(), [string[]]@("http://$server/$issuer"), $false))
    }
    $public = $new.Request.Create($by, $from.AddMinutes(1), $to.AddMinutes(-1), [Guid]::NewGuid().ToByteArray())
    return [Security.Cryptography.X509Certificates.RSACertificateExtensions]::CopyWithPrivateKey($public, $new.Key)
}

# Save-List writes the list of an authority with these revoked certificates.
function Save-List([string]$name, $by, $revoked) {
    $list = [Security.Cryptography.X509Certificates.CertificateRevocationListBuilder]::new()
    foreach ($certificate in $revoked) { $list.AddEntry($certificate, $from, 'KeyCompromise') }
    [IO.File]::WriteAllBytes((Join-Path $served $name), $list.Build($by, [Numerics.BigInteger]::One, $to, 'SHA256', [Security.Cryptography.RSASignaturePadding]::Pkcs1, $from))
}

$works = New-Signer 'CN=Example Works, O=Example' -Trusted
$again = New-Signer 'CN=Example Works, O=Another Part' -Trusted
$other = New-Signer 'CN=Somebody Else' -Trusted
$unknown = New-Signer 'CN=Example Works, O=Not Trusted'
$programs = [ordered]@{
    'one-signature'       = @($works)
    'one-publisher-twice' = @($works, $again)
    'two-publishers'      = @($works, $other)
    'second-not-trusted'  = @($works, $unknown)
    'first-not-trusted'   = @($unknown, $works)
    'only-organisation'   = @(New-Signer 'O=Example Works' -Trusted)
    'two-names'           = @(New-Signer 'CN=Example Works, CN=Somebody Else' -Trusted)
}

# Programs whose certificates name an address. nothing.crl is not in the folder, so that list does not answer.
# Windows takes a list that it has for every certificate of the same authority, whatever address the certificate
# names. So each list has an authority of its own, and Windows has to ask for each.
function New-Root([string]$name) {
    $root = (New-Request "CN=$name" -Authority).Request.CreateSelfSigned($from, $to)
    Add-Trust $root
    return $root
}
$lists = [ordered]@{ 'list-empty' = 'empty.crl'; 'list-has-it' = 'revoked.crl'; 'list-silent' = 'nothing.crl'; 'another-publisher' = 'later.crl' }
foreach ($name in $lists.Keys) {
    $list = $lists[$name]
    $root = New-Root "Example Authority of $list"
    $certificate = New-Issued 'CN=Example Works' $root $list
    if ($list -eq 'revoked.crl') { Save-List $list $root @($certificate) }
    elseif ($list -ne 'nothing.crl') { Save-List $list $root }
    $programs[$name] = @(Save-Signer $certificate)
}
# This Windows knows the root of this authority, and not the authority itself.
$root = New-Root 'Example Authority Above'
Save-List 'above.crl' $root
$between = New-Issued 'CN=Example Authority Between' $root 'above.crl' -Authority
[IO.File]::WriteAllBytes((Join-Path $served 'between.cer'), $between.RawData)
Save-List 'between.crl' $between
$programs['authority-not-known'] = @(Save-Signer (New-Issued 'CN=Example Works' $between 'between.crl' 'between.cer'))
# A stranger can give a certificate every name. Windows trusts this authority only until the program is signed.
$stranger = (New-Request 'CN=Authority of a Stranger' -Authority).Request.CreateSelfSigned($from, $to)
Add-Trust $stranger
[IO.File]::WriteAllBytes((Join-Path $served 'stranger.cer'), $stranger.RawData)
Save-List 'stranger.crl' $stranger
$programs['not-trusted'] = @(Save-Signer (New-Issued 'CN=Example Works' $stranger 'stranger.crl' 'stranger.cer'))

$signtool = Get-ChildItem "${env:ProgramFiles(x86)}/Windows Kits/10/bin/*/x64/signtool.exe" |
    Sort-Object { [version]$_.Directory.Parent.Name } | Select-Object -Last 1
if (!$signtool) { throw 'This runner has no signtool.' }
$source = Join-Path $env:RUNNER_TEMP 'main.go'
Set-Content $source "package main`n`nfunc main() {}"
$unsigned = Join-Path $env:RUNNER_TEMP 'unsigned.exe'
go build -o $unsigned $source
if ($LASTEXITCODE) { throw 'The program for the signatures was not built.' }
foreach ($name in $programs.Keys) {
    $program = Join-Path $folder "$name.exe"
    Copy-Item $unsigned $program
    $append = @()
    foreach ($signer in $programs[$name]) {
        & $signtool sign /fd SHA256 /f $signer /p $password @append $program
        if ($LASTEXITCODE -eq 1 -and $name -eq 'authority-not-known') { # it may want the authority too. The log of the test says it then
            Remove-Item $program
            break
        }
        if ($LASTEXITCODE -eq 1) { throw "signtool did not sign $name." } # 2 is only a warning
        $append = @('/as')
    }
}
Remove-Trust $stranger

# What the run has to show, and the tests that show it. A test that did not run shows nothing.
$shows = [ordered]@{
    'Each name of an app can be the one of a folder, and be read again'   = 'TestWhatIsWrittenCanBeReadAgain', 'TestAPlaceThatDoesNotFitBlocksOneAppAlone'
    'Each step of an installation, a stop after it, and the next command' = 'TestAStopAtEachStepLeavesAComputerThatTheNextCommandUnderstands', 'TestAnInstallationIsFinishedOnlyWhenNothingChanged', 'TestAnInstallationStaysUnfinishedWhenItsFolderCannotBeMoved', 'TestOnlyAnApplyWithAnApprovalEndsAStoppedInstallation'
    'The mark on each file, and none on the entry in the start menu'      = 'TestAnInstallationHasTheFilesTheMarksAndTheEntry', 'TestTheMarkIsTheOneOfExplorer'
    'A file that another program holds stays and is named'                = 'TestAFileThatAnotherProgramHoldsStaysAndIsNamed'
    'Nothing at the place of the app is replaced'                         = 'TestAPlaceThatIsTakenAtTheLastMomentStaysAsItIs', 'TestAnEntryInTheStartMenuIsNeverReplaced'
    'The folder is held, and keeps its identity'                          = 'TestTheFolderIsHeldWhileFilesAreWritten', 'TestAFolderThatThePersonUnpackedIsNotTaken'
    'The entry leads to the program and its folder'                       = 'TestTheEntryLeadsToTheProgram', 'TestWindowsNamesItsStartMenu'
    'The results of the signature, and the name of the publisher'         = 'TestWindowsChecksTheSignatureOfAProgram', 'TestEachAnswerOfWindowsHasAResult', 'TestACertificateThatWindowsDoesNotGiveIsNoName'
    'Each check of a signature ends, also without a function of Windows'  = 'TestEachCheckEndsAndAMissingFunctionNamesNobody'
    'Programs with several signatures'                                    = 'TestProgramsWithSeveralSignatures'
    'Who is asked about a certificate, and when'                          = 'TestTheListsOfRevokedCertificates', 'TestAListThatDoesNotAnswerRefusesNoProgram'
    'A program of an authority that Windows has not loaded yet'           = 'TestAnAuthorityThatIsNotLoadedYetRefusesNoGoodProgram', 'TestAnAuthorityThatThisWindowsHasNotLoaded'
    'Nobody else opens the download, and a killed engine leaves none'     = 'TestNoOtherProgramCanOpenTheDownload', 'TestAnEngineThatIsKilledLeavesNoDownload'
    'An approved app is installed, and goes with its run'                 = 'TestAnApprovedAppIsReallyInstalled'
    'A second installation waits, and the record has both apps'           = 'TestASecondInstallationWaitsAndTheRecordHasBothApps', 'TestASecondCommandDoesNothingWhileAnotherOneInstalls'
    'A removal moves everything and deletes nothing'                      = 'TestARemovalMovesEverythingAndDeletesNothing', 'TestTheEntryInTheStartMenuGoesWithTheApp'
    'An app that runs, or with an open file, stays'                       = 'TestAnAppThatRunsOrHasAnOpenFileStays', 'TestARemovalThatMustNotBeChangesNothing'
    'Each step of a removal, a stop after it, and the next command'       = 'TestAStopAtEachStepOfARemovalIsFinishedByTheNextCommand'
    'An undo takes only what its run left'                                = 'TestAnUndoTakesOnlyWhatItsRunLeft', 'TestARollbackLeavesWhatIsNotFromItsRunAndClosesTheRun', 'TestARunWhoseAppRunsStaysOpen'
}

$results = @{}
$faults = @()
function Invoke-Test([string[]]$options) {
    go test -C $engine -json -count=1 -timeout 20m @options | ForEach-Object {
        $line = try { $_ | ConvertFrom-Json } catch { $null }
        if (!$line) { Write-Host $_; return }
        if ($line.Output) { Write-Host $line.Output.TrimEnd() }
        if ($line.Test -and $line.Action -in 'pass', 'fail', 'skip') { $results[$line.Test] = $line.Action }
    }
    if ($LASTEXITCODE) { $script:faults += "The tests of $($options[-1]) failed." }
}
$env:ENDSTATE_SIGNED_PROGRAMS = $folder
$env:ENDSTATE_CERTIFICATE_SERVER = $server
$last = 'TestAnAuthorityThatThisWindowsHasNotLoaded'
Invoke-Test '-tags', 'windowsproof', '-skip', "^$last$", './internal/applinks'
Invoke-Test '-run', "^($(@($shows.Values | ForEach-Object { $_ }) -join '|'))$", './internal/commands'

# A new Windows loads the certificate of a public authority only when a program needs it, and the engine must not
# refuse a good program for that. So this copies some signed programs of this Windows, each from another pair of
# authorities: the one of its certificate, and the one of its time stamp. Then it takes these authorities away,
# with everything that Windows loaded before. Windows has some of them in itself too, so the test looks which
# program still needs one. This comes last, because it changes what this Windows trusts.
$copies = Join-Path $env:RUNNER_TEMP 'programs-without-authority'
$null = New-Item -ItemType Directory $copies
function Get-Authority($certificate) {
    $chain = [Security.Cryptography.X509Certificates.X509Chain]::new()
    $chain.ChainPolicy.RevocationMode = 'NoCheck'
    $chain.ChainPolicy.VerificationFlags = 'AllFlags'
    $null = $chain.Build($certificate)
    return $chain.ChainElements[$chain.ChainElements.Count - 1].Certificate
}
$pairs = @{}
$authorities = @{}
$found = @(Join-Path (go list -C $engine -m -f '{{.Dir}}' golang.org/x/sys) 'windows/testdata/ev-signed-file.exe')
$found += Get-ChildItem $env:ProgramFiles, ${env:ProgramFiles(x86)} -Recurse -Depth 4 -File -Filter '*.exe' -ErrorAction Ignore |
    Where-Object Length -LT 50MB | Group-Object DirectoryName | ForEach-Object { $_.Group[0].FullName }
foreach ($program in $found) {
    if ($pairs.Count -ge 12) { break }
    $signature = Get-AuthenticodeSignature -LiteralPath $program -ErrorAction Ignore
    if ($signature.Status -ne 'Valid' -or $signature.SignatureType -ne 'Authenticode') { continue }
    $pair = @($signature.SignerCertificate, $signature.TimeStamperCertificate | Where-Object { $_ } | ForEach-Object { Get-Authority $_ })
    $name = $pair.Thumbprint -join ' '
    if ($pairs[$name] -or $pair.Subject -match 'O=Microsoft|DC=microsoft') { continue } # Windows itself needs the ones of Microsoft
    $pairs[$name] = $true
    foreach ($authority in $pair) { $authorities[$authority.Thumbprint] = $authority }
    Copy-Item -LiteralPath $program (Join-Path $copies "$($pairs.Count).exe")
    Write-Host "$($pairs.Count).exe: $($pair.Subject -join ', and for the time stamp ')"
}
foreach ($authority in $authorities.Values) { Remove-Trust $authority }
foreach ($user in $env:USERPROFILE, (Join-Path $env:SystemRoot 'System32/config/systemprofile')) {
    Get-ChildItem (Join-Path $user 'AppData/LocalLow/Microsoft/CryptnetUrlCache') -Recurse -File -ErrorAction Ignore | Remove-Item -Force -ErrorAction Ignore
}
# A runner has every public authority from the start, and a policy that keeps Windows from loading one. A usual
# Windows has no such policy, so this takes it away.
$policy = 'HKLM:\SOFTWARE\Policies\Microsoft\SystemCertificates\AuthRoot'
Write-Host "The policy DisableRootAutoUpdate of this runner: $((Get-ItemProperty $policy -ErrorAction Ignore).DisableRootAutoUpdate)"
Remove-ItemProperty $policy DisableRootAutoUpdate -ErrorAction Ignore
$env:ENDSTATE_PROGRAMS_WITHOUT_AUTHORITY = $copies
$log = 'Microsoft-Windows-CAPI2/Operational' # there Windows notes what it does with certificates
wevtutil set-log $log /enabled:true /quiet:true
Invoke-Test '-tags', 'windowsproof', '-run', "^$last$", './internal/applinks'
if ($results[$last] -ne 'pass') {
    $events = @(Get-WinEvent -LogName $log -Oldest -ErrorAction Ignore | ForEach-Object { [xml]$_.ToXml() })
    Write-Host "Windows noted $($events.Count) steps with certificates. The ones with an address, and what came of each:"
    foreach ($event in $events) {
        $address = $event.SelectNodes('//*[local-name()="URL"]').InnerText
        if ($address) { Write-Host "$address, $($event.SelectNodes('//*[local-name()="Result"]').InnerText)" }
    }
    Write-Host 'The same programs, when Windows may ask every address:'
    pwsh -NoProfile -Command "Get-ChildItem '$copies' | Get-AuthenticodeSignature | Format-List Path, Status, StatusMessage"
}

$named = @($shows.Values | ForEach-Object { $_ })
$faults += @($results.Keys | Where-Object { $results[$_] -eq 'fail' -and $_ -notin $named } | Sort-Object | ForEach-Object { "$_`: failed" })
$rows = @('# Apps from a link on this Windows', '', "Windows $([Environment]::OSVersion.Version)", '', '| | | |', '|---|---|---|')
foreach ($what in $shows.Keys) {
    foreach ($test in @($shows[$what])) {
        $word = switch ($results[$test]) { 'pass' { 'Proven' } $null { 'NOT proven, it did not run' } default { 'NOT proven' } }
        if ($word -ne 'Proven') { $faults += "$test`: $word" }
        $rows += "| $what | ``$test`` | $word |"
    }
}
$rows | Write-Host
if ($env:GITHUB_STEP_SUMMARY) { Add-Content $env:GITHUB_STEP_SUMMARY $rows }
if ($faults) {
    $faults | ForEach-Object { Write-Host "- $_" }
    throw "$($faults.Count) points are not proven. The list above names them."
}
