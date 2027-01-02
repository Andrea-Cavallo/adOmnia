<#
.SYNOPSIS
  Regenerates the bitmaps of the Windows installer from the app icon: the white adOmnia mark on
  pure black with the faint dot grid of the app. The BMPs are committed; run this only when the
  icon or the layout changes (Windows, System.Drawing).
.EXAMPLE
  ./scripts/generate-installer-assets.ps1
#>
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing

$root = Resolve-Path (Join-Path $PSScriptRoot '..')
$out = Join-Path $root 'build\windows\installer\assets'
New-Item -ItemType Directory -Force -Path $out | Out-Null

# The white mark of build/appicon.png as an alpha mask: luminance above the navy background
# becomes opacity. The crop stays inside the rounded square so its border is left out.
function Get-Mark {
    $icon = [System.Drawing.Bitmap]::FromFile((Join-Path $root 'build\appicon.png'))
    $crop = New-Object System.Drawing.Rectangle 150, 120, 724, 780
    $mark = New-Object System.Drawing.Bitmap $crop.Width, $crop.Height, ([System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    for ($y = 0; $y -lt $crop.Height; $y++) {
        for ($x = 0; $x -lt $crop.Width; $x++) {
            $p = $icon.GetPixel($x + $crop.X, $y + $crop.Y)
            $lum = 0.299 * $p.R + 0.587 * $p.G + 0.114 * $p.B
            $alpha = [Math]::Max(0, [Math]::Min(255, [int](($lum - 20) * 255 / 220)))
            $mark.SetPixel($x, $y, [System.Drawing.Color]::FromArgb($alpha, 255, 255, 255))
        }
    }
    $icon.Dispose()
    return $mark
}

function New-Canvas([int]$width, [int]$height, [int]$dotStep) {
    $bmp = New-Object System.Drawing.Bitmap $width, $height, ([System.Drawing.Imaging.PixelFormat]::Format24bppRgb)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.Clear([System.Drawing.Color]::Black)
    $g.SmoothingMode = 'HighQuality'
    $g.InterpolationMode = 'HighQualityBicubic'
    $g.PixelOffsetMode = 'HighQuality'
    $g.TextRenderingHint = 'AntiAliasGridFit'
    if ($dotStep -gt 0) {
        $dot = New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(255, 22, 22, 22))
        for ($y = $dotStep / 2; $y -lt $height; $y += $dotStep) {
            for ($x = $dotStep / 2; $x -lt $width; $x += $dotStep) { $g.FillRectangle($dot, $x, $y, 1, 1) }
        }
        $dot.Dispose()
    }
    return @($bmp, $g)
}

function Draw-Mark($g, $mark, [float]$cx, [float]$top, [float]$width) {
    $height = $width * $mark.Height / $mark.Width
    # A black plate under the mark keeps the dot grid out of the logo.
    $g.FillRectangle([System.Drawing.Brushes]::Black, $cx - $width / 2 - 4, $top - 4, $width + 8, $height + 8)
    $g.DrawImage($mark, [System.Drawing.RectangleF]::new($cx - $width / 2, $top, $width, $height))
    return $top + $height
}

function Draw-Text($g, [string]$text, [string]$font, [float]$size, [System.Drawing.FontStyle]$style, [int]$gray, [float]$cx, [float]$y) {
    $f = New-Object System.Drawing.Font $font, $size, $style, ([System.Drawing.GraphicsUnit]::Pixel)
    $brush = New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(255, $gray, $gray, $gray))
    $w = $g.MeasureString($text, $f).Width
    $g.DrawString($text, $f, $brush, $cx - $w / 2, $y)
    $f.Dispose(); $brush.Dispose()
}

$mark = Get-Mark

# Welcome and finish side panel (MUI2: 164x314).
$bmp, $g = New-Canvas 164 314 8
$bottom = Draw-Mark $g $mark 82 92 74
Draw-Text $g 'adOmnia' 'Segoe UI Semibold' 20 ([System.Drawing.FontStyle]::Regular) 255 82 ($bottom + 18)
Draw-Text $g "LOCAL-FIRST  $([char]0x00B7)  NO ACCOUNT" 'Consolas' 9 ([System.Drawing.FontStyle]::Regular) 120 82 280
$g.Dispose(); $bmp.Save((Join-Path $out 'welcome.bmp'), [System.Drawing.Imaging.ImageFormat]::Bmp); $bmp.Dispose()

# Header strip of the inner pages (MUI2: 150x57, drawn on the right): the mark alone, since the
# page title sits beside it.
$bmp, $g = New-Canvas 150 57 0
$null = Draw-Mark $g $mark 118 11 32
$g.Dispose(); $bmp.Save((Join-Path $out 'header.bmp'), [System.Drawing.Imaging.ImageFormat]::Bmp); $bmp.Dispose()

$mark.Dispose()
Write-Host "Installer bitmaps written to $out"
