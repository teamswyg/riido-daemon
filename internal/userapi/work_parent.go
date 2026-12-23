package userapi

import "encoding/json"

// Work queries do not select the same fields at every parent depth. Keep
// explicit nulls distinct from fields that were never requested.
type workParentFields WorkParent

func (p *WorkParent) UnmarshalJSON(raw []byte) error {
	var v workParentFields
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return err
	}
	*p = WorkParent(v)
	p.deletedNull = string(keys["deletedAt"]) == "null"
	p.publishedNull = string(keys["isPublished"]) == "null"
	p.projectNull = string(keys["project"]) == "null"
	return nil
}

func (p WorkParent) MarshalJSON() ([]byte, error) {
	v := workParentFields(p)
	if !p.deletedNull && !p.publishedNull && !p.projectNull {
		return json.Marshal(v)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	for k, explicit := range map[string]bool{"deletedAt": p.deletedNull, "isPublished": p.publishedNull, "project": p.projectNull} {
		if explicit && fields[k] == nil {
			fields[k] = json.RawMessage("null")
		}
	}
	return json.Marshal(fields)
}
