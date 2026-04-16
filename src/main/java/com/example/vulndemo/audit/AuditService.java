package com.example.vulndemo.audit;

import org.springframework.stereotype.Service;

@Service
public class AuditService {
    public void logExport(String userId, Long reportId) {
        System.out.println("[AUDIT] Export by " + userId + " of report " + reportId);
    }
}
