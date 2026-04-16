package com.example.vulndemo.model;

import jakarta.persistence.Entity;
import jakarta.persistence.Id;

@Entity
public class Report {
    @Id private Long id;
    private String tenantId;
    private String title;

    public Report() {}
    public Report(Long id, String tenantId, String title) {
        this.id = id; this.tenantId = tenantId; this.title = title;
    }

    public Long getId() { return id; }
    public String getTenantId() { return tenantId; }
    public String getTitle() { return title; }
}
