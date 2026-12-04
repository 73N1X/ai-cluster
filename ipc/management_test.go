package ipc

import "testing"

func TestManagementMethodsAllowed(t *testing.T) {

	methods := []string{
		MethodGetAvailability,
		MethodPauseWorker,
		MethodResumeWorker,
		MethodSetGamingMode,
		MethodCancelActiveJobs,
		MethodStopWorker,
	}

	for _, method := range methods {

		if !ValidateMethod(method) ||
			!IsManagementMethod(method) {

			t.Fatalf(
				"management method rejected: %s",
				method,
			)
		}
	}

	if !ValidateMethod(MethodGetHardwareSnapshot) {
		t.Fatal("legacy method rejected")
	}

	if IsManagementMethod(MethodGetHardwareSnapshot) {
		t.Fatal("legacy method misclassified")
	}

	for _, method := range []string{
		"ipc.executeCommand",
		"ipc.runShell",
		"ipc.killProcess",
	} {
		if ValidateMethod(method) {
			t.Fatalf(
				"unsupported method accepted: %s",
				method,
			)
		}
	}
}

func TestManagementRequestFrame(t *testing.T) {

	request, err := NewRequest(
		MethodSetGamingMode,
		GamingModeRequest{Enabled: true},
	)

	if err != nil {
		t.Fatal(err)
	}

	if request.Version != ProtocolVersion {
		t.Fatal("unexpected protocol version")
	}

	if _, err := Frame(request); err != nil {
		t.Fatal(err)
	}
}
