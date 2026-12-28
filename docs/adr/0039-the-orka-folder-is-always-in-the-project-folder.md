# The orka Folder is always in the project folder

The orka Folder is always `.orka` in the folder where orka starts. There is no option for another path. A person who does not want `.orka` in a repo that is not theirs adds it to `.gitignore` or `.git/info/exclude`.

## Considered Options

- **A `--orka-folder` option**, as the first brief suggested. Rejected because git can already ignore the folder, so the option adds a second place for the start-up check to handle.
