# Records docs/demo/demo.gif from the fixtures in testdata/. Run it in
# Docker with: make demo
Output docs/demo/demo.gif

Set Shell bash
Set FontSize 16
Set Width 1200
Set Height 640
Set Padding 20
Set TypingSpeed 40ms
Set Theme "Builtin Dark"

Hide
Type "export PATH=/src/bin:$PATH PS1='$ ' && cd /src && clear"
Enter
Show

Type "minutelint testdata/bad"
Sleep 400ms
Enter
Sleep 4s

Type "minutelint fix --dry-run testdata/bad/ML001.yml testdata/bad/ML002.yml"
Sleep 400ms
Enter
Sleep 5s
