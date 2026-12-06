module rex-plugins/dictation

go 1.27.4

require (
	github.com/gen2brain/malgo v0.11.28
	golang.org/x/sys v0.50.0
	golang.org/x/term v0.48.0
	rex-plugins/t-rex v0.0.0
)

require github.com/BurntSushi/toml v1.6.0 // indirect

// t-rex is the module beside this one in the repository.
replace rex-plugins/t-rex => ../t-rex
