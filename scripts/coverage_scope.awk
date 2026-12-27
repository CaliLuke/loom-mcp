# Apply after merging so even a profile containing only test helpers is validated.
NR == 1 { print; next }
{
  path = $1
  sub(/^github[.]com\/CaliLuke\/loom-mcp\/v2\//, "", path)
  if (path ~ /(^|\/)(gen|mocks)\// ||
      path ~ /^codegen\/(agent\/tests\/testscenarios|testhelpers)\// ||
      path ~ /^eval\/(control\/)?testfixture\// ||
      path ~ /^(integration_tests\/framework|testutil)\// ||
      path ~ /^runtime\/agent\/(engine\/enginetest|runstore\/runstoretest|session\/sessiontest)\//) {
    next
  }
  print
  kept++
}
END {
  if (!kept) {
    print "no coverage blocks remain in scope" > "/dev/stderr"
    exit 1
  }
}
