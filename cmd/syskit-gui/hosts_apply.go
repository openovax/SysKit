package main

// hostsApplyArg finds the hidden mode this executable runs in when the system
// starts it elevated to write the hosts file, and returns the request path.
// The request carries no file path of its own: the helper writes the system
// hosts file it resolves itself, so the elevation cannot write elsewhere.
func hostsApplyArg(args []string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--hosts-apply" {
			return args[i+1], true
		}
	}
	return "", false
}
