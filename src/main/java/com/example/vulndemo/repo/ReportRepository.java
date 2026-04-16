package com.example.vulndemo.repo;

import com.example.vulndemo.model.Report;
import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.stereotype.Repository;

@Repository
public interface ReportRepository extends JpaRepository<Report, Long> {
    // Deliberately NO findByTenantIdAndId — this is the bug
}
