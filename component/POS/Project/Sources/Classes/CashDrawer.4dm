// A drawer on a printer's DK port (printer URI) or a standalone serial drawer (driver=apg).
Class extends _Device

Class constructor($target : Text; $device : Text)
	Super($target; $device)

// Never retry automatically when .delivery="unknown".
Function open($pin : Integer; $pulseMs : Integer)->$result : Object
	var $extra : Collection
	$extra:=New collection
	If ($pin#0)
		$extra.push("--pin"; String($pin))
	End if
	If ($pulseMs#0)
		$extra.push("--pulse-ms"; String($pulseMs))
	End if
	$result:=This._invoke("drawer-open"; $extra)

// .value.status.drawerOpen exists only when the URI has openLevel=high|low.
Function status()->$result : Object
	$result:=This._invoke("drawer-status"; New collection)
