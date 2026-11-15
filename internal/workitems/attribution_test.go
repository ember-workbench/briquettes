package workitems

import "testing"

func TestAttributionRequiresActorIdentity(t *testing.T) {
	if err := ValidateAttribution(Attribution{ActorName: "actor", ActorID: "uid"}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []Attribution{{}, {ActorID: "uid"}, {ActorName: "actor"}, {ActorID: " ", ActorName: "actor"}, {ActorID: "uid", ActorName: " "}} {
		if ValidateAttribution(a) == nil {
			t.Fatalf("accepted %+v", a)
		}
	}
}
