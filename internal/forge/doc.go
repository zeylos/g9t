// Package forge gives access to pull requests on GitHub and merge requests on
// GitLab through the commands gh and glab. It uses no API library.
//
// The caller gives the kind of the forge. Detect reads the host and the
// repository path of the remote URL for that kind. New returns the Forge for
// the repository. The Runner runs the tool with no terminal. Package forgetest has fakes for
// the tests.
package forge
