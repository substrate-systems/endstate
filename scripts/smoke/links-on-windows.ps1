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

function Remove-Trust($certificate) {
    $roots = [Security.Cryptography.X509Certificates.X509Store]::new('Root', 'LocalMachine')
    $roots.Open('ReadWrite')
    $roots.Remove([Security.Cryptography.X509Certificates.X509Certificate2]::new($certificate.RawData))
    $roots.Close()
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
# This Windows knows the root of these two authorities, and not the authorities themselves. Only an address in the
# certificate of the program leads to them. Each test has its own one, because Windows keeps what it got.
$root = New-Root 'Example Authority Above'
Save-List 'above.crl' $root
$parts = [ordered]@{ 'authority-not-known' = 'between'; 'authority-in-the-step' = 'step' }
foreach ($name in $parts.Keys) {
    $part = $parts[$name]
    $authority = New-Issued "CN=Example Authority of $part" $root 'above.crl' -Authority
    [IO.File]::WriteAllBytes((Join-Path $served "$part.cer"), $authority.RawData)
    Save-List "$part.crl" $authority
    $programs[$name] = @(Save-Signer (New-Issued 'CN=Example Works' $authority "$part.crl" "$part.cer"))
}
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
    'The results of the signature, and the name of the publisher'         = 'TestWindowsChecksTheSignatureOfAProgram', 'TestEachAnswerOfWindowsHasAResult', 'TestAnExpiredCertificateIsRefusedWhenItsTimeStampWasChecked', 'TestACertificateThatWindowsDoesNotGiveIsNoName'
    'Each check of a signature ends, also without a function of Windows'  = 'TestEachCheckEndsAndAMissingFunctionNamesNobody'
    'The certificate of a server, and no address in it is asked'          = 'TestNoAddressInTheCertificateOfAServerIsAsked'
    'Programs with several signatures'                                    = 'TestProgramsWithSeveralSignatures'
    'Who is asked about a certificate, and when'                          = 'TestTheListsOfRevokedCertificates', 'TestAListThatDoesNotAnswerRefusesNoProgram', 'TestOnlyAnAnswerAboutEachCertificateCountsAsOne'
    'A program whose authority comes with the step of the engine'         = 'TestAnAuthorityThatIsNotLoadedYetRefusesNoGoodProgram', 'TestAnAuthorityThatComesWithTheStepOfTheEngine'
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
Invoke-Test '-tags', 'windowsproof', './internal/applinks'
Invoke-Test '-run', "^($(@($shows.Values | ForEach-Object { $_ }) -join '|'))$", './internal/commands'

$named = @($shows.Values | ForEach-Object { $_ })
$faults += @($results.Keys | Where-Object { $results[$_] -eq 'fail' -and $_ -notin $named } | Sort-Object | ForEach-Object { "$_`: failed" })
$rows = @('# Apps from a link on this Windows', '', "Windows $([Environment]::OSVersion.Version)", '', '| | | |', '|---|---|---|')
foreach ($what in $shows.Keys) {
    foreach ($test in @($shows[$what])) {
        $word = switch ($results[$test]) { 'pass' { 'Proven' } $null { 'NOT proven, it did not run' } 'skip' { 'NOT proven, this Windows does not have what the test needs' } default { 'NOT proven' } }
        if ($word -ne 'Proven') { $faults += "$test`: $word" }
        $rows += "| $what | ``$test`` | $word |"
    }
}
$rows += '', 'Not proven by this run: that Windows gets a real public authority from Microsoft. docs/testing/links-on-windows.md has all that it cannot show.'
$rows | Write-Host
if ($env:GITHUB_STEP_SUMMARY) { Add-Content $env:GITHUB_STEP_SUMMARY $rows }
if ($faults) {
    $faults | ForEach-Object { Write-Host "- $_" }
    throw "$($faults.Count) points are not proven. The list above names them."
}
