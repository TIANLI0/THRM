param(
    [string]$BridgePath = (Join-Path $PSScriptRoot '..\build\bin\bridge\THRM TempBridge.exe')
)

# Load the published assembly without starting the monitor or touching a GPU.
$ErrorActionPreference = 'Stop'
[void][System.Reflection.Assembly]::LoadFrom((Resolve-Path -LiteralPath $BridgePath).Path)

function Assert-PowerReading([string]$Model, [double]$Watts, [double]$Expected) {
    $actual = [THRM.TempBridge.PowerSensor]::NormalizeWatts($Watts, $Model)
    if ($actual -ne $Expected) {
        throw "Power reading for '$Model' at $Watts W was $actual W, expected $Expected W"
    }
}

# #70: crossing 250 W in either direction must not leave a hole in the curve.
$laptop = 'NVIDIA GeForce RTX Laptop GPU'
foreach ($watts in 246.5, 250, 250.1, 255, 260, 255, 246.5) {
    Assert-PowerReading $laptop $watts $watts
}
Assert-PowerReading $laptop 259.86 259.9
Assert-PowerReading 'NVIDIA GeForce RTX 4080 LAPTOP GPU' 593 0  # #41: spurious wake sample
Assert-PowerReading 'NVIDIA GeForce RTX 5090' 600 600
Assert-PowerReading '' 320 320  # CPU or unknown model
foreach ($invalid in 0, -1, 2001, [double]::NaN, [double]::PositiveInfinity) {
    Assert-PowerReading '' $invalid 0
}
Write-Output 'TempBridge power checks passed.'
