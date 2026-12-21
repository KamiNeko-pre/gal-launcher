param(
    [Parameter(Mandatory = $true)]
    [ValidateNotNullOrEmpty()]
    [string]$RequestBase64
)

$ErrorActionPreference = 'Stop'

function Write-JsonResult($value, [int]$exitCode = 0) {
    $json = ConvertTo-Json -InputObject $value -Depth 8 -Compress
    [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
    [Console]::Out.WriteLine($json)
    exit $exitCode
}

try {
    if ($RequestBase64.Length -gt 65536) { throw 'Request is too large.' }
    $requestBytes = [Convert]::FromBase64String($RequestBase64)
    $requestJson = [System.Text.Encoding]::UTF8.GetString($requestBytes)
    $request = ConvertFrom-Json -InputObject $requestJson
    $action = [string]$request.action
    $requestedPath = [string]$request.path
    if ($action -notin @('mount', 'dismount')) { throw 'Unsupported ISO action.' }
    if ([string]::IsNullOrWhiteSpace($requestedPath)) { throw 'ISO path is required.' }

    $imagePath = [System.IO.Path]::GetFullPath($requestedPath)
    if (-not [string]::Equals([System.IO.Path]::GetExtension($imagePath), '.iso', [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'Only ISO disk images are supported.'
    }

    if ($action -eq 'mount') {
        if (-not (Test-Path -LiteralPath $imagePath -PathType Leaf)) { throw 'ISO image file was not found.' }

        $image = Get-DiskImage -ImagePath $imagePath -ErrorAction SilentlyContinue
        $attachedBefore = ($null -ne $image -and $image.Attached -eq $true)
        $mountedByUs = $false
        if (-not $attachedBefore) {
            $image = Mount-DiskImage -ImagePath $imagePath -PassThru -ErrorAction Stop
            $mountedByUs = $true
        }

        if ($null -eq $image) { $image = Get-DiskImage -ImagePath $imagePath -ErrorAction Stop }
        if ($image.Attached -ne $true) { throw 'Windows did not attach the ISO image.' }

        $volumes = New-Object System.Collections.Generic.List[object]
        $entries = New-Object System.Collections.Generic.List[object]
        $warnings = New-Object System.Collections.Generic.List[string]
        $listingTruncated = $false
        try {
            $volumeIndex = 0
            foreach ($volume in @($image | Get-Volume -ErrorAction Stop)) {

                    $rootPath = $null
                    if ($volume.DriveLetter) {
                        $rootPath = '{0}:\' -f $volume.DriveLetter
                    } elseif ($volume.Path) {
                        $rootPath = [string]$volume.Path
                    }
                    $volumeRecord = [ordered]@{
                        index = $volumeIndex
                        driveLetter = if ($volume.DriveLetter) { [string]$volume.DriveLetter } else { $null }
                        label = if ($volume.FileSystemLabel) { [string]$volume.FileSystemLabel } else { '' }
                        fileSystem = if ($volume.FileSystem) { [string]$volume.FileSystem } else { '' }
                        rootPath = $rootPath
                    }
                    $volumes.Add([pscustomobject]$volumeRecord)

                    if ($rootPath -and $entries.Count -lt 500) {
                        try {
                            $pendingDirectories = New-Object 'System.Collections.Generic.Stack[string]'
                            $pendingDirectories.Push($rootPath)
                            $rootPrefix = $rootPath.TrimEnd([char[]]@('\', '/')) + '\'
                            while ($pendingDirectories.Count -gt 0 -and $entries.Count -lt 500) {
                                $currentDirectory = $pendingDirectories.Pop()
                                $remaining = 500 - $entries.Count
                                $children = @(Get-ChildItem -LiteralPath $currentDirectory -Force -ErrorAction Stop | Select-Object -First ($remaining + 1))
                                if ($children.Count -gt $remaining) { $listingTruncated = $true }
                                foreach ($entry in $children | Select-Object -First $remaining) {
                                    $isDirectory = [bool]$entry.PSIsContainer
                                    $relativePath = ([string]$entry.FullName).Substring($rootPrefix.Length).Replace('\', '/')
                                    $entries.Add([pscustomobject]@{
                                        volumeIndex = $volumeIndex
                                        name = [string]$entry.Name
                                        relativePath = $relativePath
                                        isDirectory = $isDirectory
                                        extension = if ($isDirectory) { '' } else { [System.IO.Path]::GetExtension([string]$entry.Name) }
                                    })
                                    if ($isDirectory -and (($entry.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -eq 0)) {
                                        $pendingDirectories.Push([string]$entry.FullName)
                                    }
                                }
                            }
                            if ($pendingDirectories.Count -gt 0) { $listingTruncated = $true }
                        } catch {
                            $warnings.Add(('Could not list volume {0}: {1}' -f $volumeIndex, $_.Exception.Message))
                        }
                    } elseif ($rootPath) {
                        $listingTruncated = $true
                    }
                    $volumeIndex++
            }
        } catch {
            $warnings.Add(('Could not inspect image volumes: {0}' -f $_.Exception.Message))
        }
        if ($listingTruncated) { $warnings.Add('The ISO listing was limited to the first 500 entries.') }

        Write-JsonResult ([ordered]@{
            ok = $true
            attachedBefore = [bool]$attachedBefore
            attachedAfter = [bool]$image.Attached
            mountedByUs = [bool]$mountedByUs
            volumes = @($volumes.ToArray())
            entries = @($entries.ToArray())
            listingTruncated = [bool]$listingTruncated
            warnings = @($warnings.ToArray())
        })
    }

    $image = Get-DiskImage -ImagePath $imagePath -ErrorAction SilentlyContinue
    if ($null -eq $image -or $image.Attached -ne $true) {
        Write-JsonResult ([ordered]@{ ok = $true; attached = $false; dismounted = $false })
    }

    # The caller must enforce lease ownership: Windows may detach an ISO even
    # while files on it remain open. Absence of -Force is not a usage guard.
    Dismount-DiskImage -ImagePath $imagePath -ErrorAction Stop | Out-Null
    $image = Get-DiskImage -ImagePath $imagePath -ErrorAction SilentlyContinue
    if ($null -ne $image -and $image.Attached -eq $true) { throw 'Windows left the ISO image attached.' }
    Write-JsonResult ([ordered]@{ ok = $true; attached = $false; dismounted = $true })
} catch {
    Write-JsonResult ([ordered]@{
        ok = $false
        code = 'iso_operation_failed'
        error = [string]$_.Exception.Message
    }) 1
}
