// Vendor-neutral, chainable receipt document. No printer bytes in 4D.
// $style: {align: "left"|"center"|"right"; bold: Boolean; double: Boolean}
property ops : Collection

Class constructor()
	This.ops:=New collection

Function line($value : Text; $style : Object)->$self : cs.Receipt
	$self:=This._add("text"; New object("value"; $value); $style)

Function row($left : Text; $right : Text; $style : Object)->$self : cs.Receipt
	$self:=This._add("row"; New object("left"; $left; "right"; $right); $style)

Function feed($lines : Integer)->$self : cs.Receipt
	$self:=This._add("feed"; New object("lines"; $lines); Null)

Function qr($value : Text; $size : Integer)->$self : cs.Receipt
	$self:=This._add("qr"; New object("value"; $value; "size"; $size; "align"; "center"); Null)

// PNG no wider than the print head. The route for logos, any script, and TSP100.
Function image($file : 4D.File)->$self : cs.Receipt
	var $path : Text
	If (Is Windows)
		$path:=$file.platformPath
	Else
		$path:=File($file.platformPath; fk platform path).path
	End if
	$self:=This._add("image"; New object("path"; $path); Null)

Function cut($mode : Text)->$self : cs.Receipt
	$self:=This._add("cut"; New object("mode"; $mode); Null)

Function openDrawer($pin : Integer; $pulseMs : Integer)->$self : cs.Receipt
	$self:=This._add("drawer"; New object("pin"; $pin; "ms"; $pulseMs); Null)

Function toObject()->$job : Object
	$job:=New object("schema"; 1; "ops"; This.ops)

Function _add($op : Text; $fields : Object; $style : Object)->$self : cs.Receipt
	var $entry : Object
	var $key : Text
	$entry:=New object
	If ($style#Null)
		$entry:=OB Copy($style)
	End if
	For each ($key; $fields)
		$entry[$key]:=$fields[$key]
	End for each
	$entry.op:=$op
	This.ops.push($entry)
	$self:=This
