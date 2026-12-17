# A disposable, in-memory Windows Forms UI for TestNestedWindowsForms.
# No commands, URLs or paths are accepted from the application under test.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:GLIDE_TEST_FORM -ne '1') {
    throw 'This fixture requires the disposable Windows test runner.'
}
Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$form = [System.Windows.Forms.Form]::new()
$form.Text = 'Glide sample itinerary'
$form.StartPosition = 'Manual'
$form.Location = [System.Drawing.Point]::new(12, 12)
$form.ClientSize = [System.Drawing.Size]::new(470, 300)
$panel = [System.Windows.Forms.GroupBox]::new()
$panel.Text = 'Travel details'
$panel.SetBounds(12, 12, 446, 231)
$form.Controls.Add($panel)
$fields = @()
foreach ($name in 'Region', 'Destination', 'Hotel', 'Private', 'Locked', 'Disabled') {
    $y = 24 + 33 * $fields.Count
    $label = [System.Windows.Forms.Label]::new()
    $label.Text = $name
    $label.SetBounds(12, $y + 3, 114, 22)
    $panel.Controls.Add($label)
    $field = [System.Windows.Forms.TextBox]::new()
    $field.Name = $name
    $field.AccessibleName = $name
    $field.SetBounds(136, $y, 280, 26)
    $field.UseSystemPasswordChar = $name -eq 'Private'
    $field.ReadOnly = $name -eq 'Locked'
    $field.Enabled = $name -ne 'Disabled'
    $field.Text = 'Initial'
    $panel.Controls.Add($field)
    $fields += $field
}
# Start on a button so a blinking caret cannot change the preview.
$start = [System.Windows.Forms.Button]::new()
$start.Text = 'Ready'
$start.SetBounds(320, 252, 115, 30)
$form.Controls.Add($start)
$form.Add_Shown({
    $form.Activate()
    $start.Select()
    $form.Refresh()
    $handles = @($form.Handle.ToInt64()) + @($fields[0..2] | ForEach-Object { $_.Handle.ToInt64() })
    [Console]::WriteLine('ready ' + ($handles -join ' '))
})
try {
    [System.Windows.Forms.Application]::Run($form)
} finally {
    $form.Dispose()
}
